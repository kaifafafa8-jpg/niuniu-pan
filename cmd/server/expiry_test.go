package main

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// captureLog sends slog's output to the returned buffer until the test ends; read it once the goroutines
// that log are done (slog's handler serialises its own writes).
func captureLog(t *testing.T) *bytes.Buffer {
	var logs bytes.Buffer
	// SetDefault also points the log package at the new handler, and setting prev back does not undo that.
	prev, out, flags := slog.Default(), log.Writer(), log.Flags()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev); log.SetOutput(out); log.SetFlags(flags) })
	return &logs
}

// TestRule_DailyExpiryNoDeadlock: the daily cleanup fails stale uploads while the transcoder updates the
// statuses of fresh uploads in the same folders and the KOL deletes posts. A deadlock fails one side:
// a status update or a delete here, or the expiry, which only logs it.
func TestRule_DailyExpiryNoDeadlock(t *testing.T) {
	we := newWorkerEnv(t)
	logs := captureLog(t)
	k := we.newKol()
	old := we.now.Add(-48 * time.Hour)
	var failed atomic.Int64
	var mu sync.Mutex
	var errs []string
	fail := func(what string, err any) {
		if failed.Add(1) <= 3 {
			mu.Lock()
			errs = append(errs, fmt.Sprint(what, ": ", err))
			mu.Unlock()
		}
	}
	for round := range 20 {
		var folders []string
		var fresh []uint64
		for range 3 {
			f := we.kolFolder(k, "f")
			folders = append(folders, f)
			for i := range 12 {
				created := old
				if i%3 == 0 {
					created = we.now
				}
				id := we.exec(`INSERT INTO videos (folder_id, title, status, size_bytes, created_at) VALUES (?, 't', 1, 1, ?)`, f, created)
				if created == we.now {
					fresh = append(fresh, id)
				}
			}
		}
		stop := make(chan struct{})
		var wg sync.WaitGroup
		for w := range 4 { // the transcoder: conditional status updates of fresh uploads, by id
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := w; ; i++ {
					select {
					case <-stop:
						return
					default:
					}
					id := fresh[i*5%len(fresh)]
					for _, st := range [][2]int{{1, 2}, {2, 1}} {
						if _, err := testDB.Exec(`UPDATE videos SET status = ? WHERE id = ? AND status = ?`, st[1], id, st[0]); err != nil {
							fail("status update", err)
						}
					}
				}
			}()
		}
		wg.Add(1)
		go func() { // the KOL deletes one of the folders meanwhile
			defer wg.Done()
			if w := we.raw(call{method: "DELETE", path: "/api/v1/kol/posts/" + folders[round%3], token: k.token}); w.Code != http.StatusNoContent {
				fail("delete folder", w.Body)
			}
		}()
		for range 30 {
			we.w.Cleanup(context.Background())
		}
		close(stop)
		wg.Wait()
	}
	if n := strings.Count(logs.String(), `level=ERROR msg="cleanup expire uploads"`); n != 0 {
		fail("expiry", fmt.Sprintf("failed %d times", n))
	}
	if n := failed.Load(); n != 0 {
		t.Fatalf("%d writes failed alongside the daily expiry, e.g. %v", n, errs)
	}
}

// TestRule_DailyExpiryLocksOneRowAtATime: while the daily expiry waits for one stale upload that another
// transaction holds, it holds no other row or index entry, of videos or of posts, so it cannot close a
// cycle with anything. One UPDATE over the status index held its entries and the rows before.
func TestRule_DailyExpiryLocksOneRowAtATime(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	old := we.now.Add(-48 * time.Hour)
	f := we.kolFolder(k, "f")
	var videos, posts []uint64
	addVideo := func(created time.Time) uint64 {
		return we.exec(`INSERT INTO videos (folder_id, title, status, size_bytes, created_at) VALUES (?, 't', 1, 1, ?)`, f, created)
	}
	addPost := func(created time.Time) uint64 {
		return we.exec(`INSERT INTO posts (kol_id, folder_id, text, media_type, media_count, status, created_at)
			VALUES (?, ?, 't', 1, 1, 1, ?)`, k.id, we.exec(`INSERT INTO folders (kol_id, name, created_at) VALUES (?, 'p', ?)`, k.id, created), created)
	}
	for range 3 {
		videos, posts = append(videos, addVideo(old)), append(posts, addPost(old))
	}
	// Under 24 hours old: still uploading, never expired.
	freshVideo, freshPost := addVideo(we.now.Add(-23*time.Hour)), addPost(we.now.Add(-23*time.Hour))
	hold := func(table string, id uint64) (*sql.Tx, uint64) {
		tx, err := testDB.Begin()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { tx.Rollback() })
		if _, err := tx.Exec(`SELECT id FROM `+table+` WHERE id = ? FOR UPDATE`, id); err != nil {
			t.Fatal(err)
		}
		// data_locks.thread_id is not the owner: InnoDB makes record locks anew when it splits, merges or
		// reorganizes a page, under the thread that did it. The table lock is only ever made by its own
		// connection, so it gives the transaction's id, which stays. information_schema.innodb_trx is cached.
		var trx uint64
		if err := tx.QueryRow(`SELECT engine_transaction_id FROM performance_schema.data_locks
			WHERE thread_id = PS_CURRENT_THREAD_ID() AND object_schema = DATABASE() AND lock_type = 'TABLE'`).Scan(&trx); err != nil {
			t.Fatal(err)
		}
		return tx, trx
	}
	// The middle one of each, so the expiry has passed a stale row before it waits.
	vtx, vid := hold("videos", videos[1])
	ptx, pid := hold("posts", posts[1])
	done := make(chan struct{})
	go func() { we.w.Cleanup(context.Background()); close(done) }()
	waitAndCheck := func(table string) {
		t.Helper()
		for start := time.Now(); ; time.Sleep(10 * time.Millisecond) {
			var waiting int
			if err := testDB.QueryRow(`SELECT COUNT(*) FROM performance_schema.data_locks
				WHERE object_schema = DATABASE() AND object_name = ? AND lock_status = 'WAITING'`, table).Scan(&waiting); err != nil {
				t.Fatal(err)
			}
			if waiting > 0 {
				break
			}
			if time.Since(start) > 5*time.Second {
				t.Fatalf("the expiry never waited for the held row of %s", table)
			}
		}
		rows, err := testDB.Query(`SELECT object_name, COALESCE(index_name, ''), lock_mode, COALESCE(lock_data, '') FROM performance_schema.data_locks
			WHERE object_schema = DATABASE() AND lock_type = 'RECORD' AND lock_status = 'GRANTED' AND engine_transaction_id NOT IN (?, ?)`, vid, pid)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var held []string
		for rows.Next() {
			var table, index, mode, data string
			if err := rows.Scan(&table, &index, &mode, &data); err != nil {
				t.Fatal(err)
			}
			held = append(held, fmt.Sprintf("%s.%s %s %s", table, index, mode, data))
		}
		if len(held) > 0 {
			t.Fatalf("waiting on %s, the expiry holds %d locks, e.g. %v", table, len(held), held[:min(len(held), 5)])
		}
	}
	waitAndCheck("videos")
	vtx.Rollback()
	waitAndCheck("posts")
	ptx.Rollback()
	<-done
	for i := range videos {
		if st := we.videoStatus(fmt.Sprint(videos[i])); st != 4 {
			t.Fatalf("stale video %d: status %d, want 4", videos[i], st)
		}
		if st := we.postStatus(fmt.Sprint(posts[i])); st != 3 {
			t.Fatalf("stale post %d: status %d, want 3", posts[i], st)
		}
	}
	if v, p := we.videoStatus(fmt.Sprint(freshVideo)), we.postStatus(fmt.Sprint(freshPost)); v != 1 || p != 1 {
		t.Fatalf("uploads under 24 hours old: video %d, post %d, want both still 1", v, p)
	}
}
