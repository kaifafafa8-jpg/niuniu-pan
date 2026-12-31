package main

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
)

// What time does: uploads that never came are failed, and leftovers are deleted every day.

// unfilled is a video and a version, in one post, that wait for their files from now on.
func (e *env) unfilled(k kolAccount) (id, video, version string) {
	e.t.Helper()
	p, _ := e.kolPost(k, "f", "", media.PostImages, 1)
	id = p["id"].(string)
	return id, e.addVideo(k, id, "v", post.VideoUploading), p["version"].(string)
}

// An upload has 24 hours, as long as the token for it is good. The queue sees to it at its next look, and the KOL is told.
func TestRule_StaleUploads(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	id, video, version := we.unfilled(k)
	we.now = we.now.Add(time.Second)
	_, laterVideo, laterVersion := we.unfilled(k)

	we.now = we.now.Add(24*time.Hour - time.Second)
	we.runQueue(we.w, func() bool {
		return we.videoStatus(video) == post.VideoFailed && we.versionStatus(version) == post.Failed
	})
	we.w.ExpireUploads(context.Background()) // stopped, the queue may not have looked at all of them
	if v, p := we.videoStatus(laterVideo), we.versionStatus(laterVersion); v != post.VideoUploading || p != post.Uploading {
		t.Fatalf("a second younger: the video has status %d, the version %d", v, p)
	}
	if p := we.post(k, id); p["uploading"] != false || p["own_failed"] != true || p["videos"].(map[string]any)["failed"] != 1.0 {
		t.Fatalf("the KOL sees %v", p)
	}
}

// At the same time uploads end and posts are deleted. A deadlock would fail one of the three, and the expiry only logs it.
func TestRule_StaleUploadsNoDeadlock(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	logs := captureLog(t)
	k := we.newKol()
	for range 10 {
		var stale, fresh []string
		for range 3 {
			id, _, _ := we.unfilled(k)
			for range 10 {
				we.addVideo(k, id, "v", post.VideoUploading)
			}
			stale = append(stale, id)
		}
		we.now = we.now.Add(24 * time.Hour)
		for range 4 {
			_, video, _ := we.unfilled(k)
			fresh = append(fresh, video)
		}
		_, _, tokens := we.pictures(k, 1)
		loc := we.begin(tokens[0], len(png))
		stop := make(chan struct{})
		var busy, ends sync.WaitGroup
		untilStopped := func(do func()) {
			busy.Go(func() {
				for {
					select {
					case <-stop:
						return
					default:
						do()
					}
				}
			})
		}
		untilStopped(func() { we.w.ExpireUploads(context.Background()) })
		for _, video := range fresh {
			untilStopped(func() { // as the transcoder writes that it is there, and back again
				for _, status := range []int{post.VideoProcessing, post.VideoUploading} {
					if _, err := testDB.Exec(`UPDATE videos SET status = ? WHERE id = ? AND status = ?`, status, video, 3-status); err != nil {
						t.Error(err)
					}
				}
			})
		}
		ends.Go(func() {
			if w := we.patch(loc, 0, png); w.Code != http.StatusNoContent {
				t.Errorf("upload = %d %s", w.Code, w.Body)
			}
		})
		for _, id := range stale {
			ends.Go(func() {
				if w := we.raw(call{method: "DELETE", path: "/api/v1/kol/posts/" + id, token: k.token}); w.Code != http.StatusNoContent {
					t.Errorf("delete = %d %s", w.Code, w.Body)
				}
			})
		}
		ends.Wait()
		close(stop)
		busy.Wait()
	}
	if strings.Contains(logs.String(), `level=ERROR msg="expire uploads"`) {
		t.Fatal("the expiry has failed, as its log says")
	}
}

// While it waits for one row the expiry holds no other, nor an entry of an index, so it cannot be part of a deadlock. One
// UPDATE over the index of statuses held its entries and the rows before.
func TestRule_ExpiryLocksOneRowAtATime(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	videos, versions := make([]string, 3), make([]string, 3)
	for i := range videos {
		_, videos[i], versions[i] = we.unfilled(k)
	}
	we.now = we.now.Add(24 * time.Hour)
	hold := func(table, id string) (*sql.Tx, string) {
		t.Helper()
		tx, err := testDB.Begin()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { tx.Rollback() })
		if _, err := tx.Exec(`SELECT id FROM `+table+` WHERE id = ? FOR UPDATE`, id); err != nil {
			t.Fatal(err)
		}
		// data_locks.thread_id is not the owner: InnoDB makes record locks anew when it splits, merges or reorganizes a page,
		// under the thread that did it. The table lock is only ever made by its own connection, so it gives the transaction's
		// id, which stays. information_schema.innodb_trx is cached.
		var trx string
		if err := tx.QueryRow(`SELECT engine_transaction_id FROM performance_schema.data_locks
			WHERE thread_id = PS_CURRENT_THREAD_ID() AND object_schema = DATABASE() AND lock_type = 'TABLE'`).Scan(&trx); err != nil {
			t.Fatal(err)
		}
		return tx, trx
	}
	// The middle one of each, so that the expiry has passed one before it waits.
	video, videoTrx := hold("videos", videos[1])
	version, versionTrx := hold("versions", versions[1])
	done := make(chan struct{})
	go func() { we.w.ExpireUploads(context.Background()); close(done) }()
	for _, held := range []struct {
		table string
		tx    *sql.Tx
	}{{"videos", video}, {"versions", version}} {
		for start := time.Now(); we.rows(`SELECT 1 FROM performance_schema.data_locks
			WHERE object_schema = DATABASE() AND object_name = ? AND lock_status = 'WAITING'`, held.table) == 0; time.Sleep(10 * time.Millisecond) {
			if time.Since(start) > 5*time.Second {
				t.Fatalf("the expiry does not wait for the row of %s", held.table)
			}
		}
		if n := we.rows(`SELECT 1 FROM performance_schema.data_locks WHERE object_schema = DATABASE() AND lock_type = 'RECORD'
			AND lock_status = 'GRANTED' AND engine_transaction_id NOT IN (?, ?)`, videoTrx, versionTrx); n > 0 {
			t.Fatalf("waiting for %s, the expiry holds %d locks", held.table, n)
		}
		held.tx.Rollback()
	}
	<-done
	for i := range videos {
		if v, p := we.videoStatus(videos[i]), we.versionStatus(versions[i]); v != post.VideoFailed || p != post.Failed {
			t.Fatalf("in the end the video has status %d, the version %d", v, p)
		}
	}
}

// What is stored without a reason goes once it is a day old: segments but those of videos that are processed or about to be,
// avatars, covers and pictures of folders but the current ones. What does not say whose it is stays. For the files of posts see SweepKeepsNamedFiles.
func TestRule_DailySweep(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	id := we.kolFolder(k, "f")
	kol := we.parseUint(k.id)
	var segments, static []string // what stays
	seed := func(object string, stays bool) {
		bucket, kept := we.static, &static
		if strings.HasPrefix(object, "videos/") {
			bucket, kept = we.videos, &segments
		}
		bucket.Seed(object, []byte("x"), we.now)
		if stays {
			*kept = append(*kept, object)
		}
	}
	for status, stays := range map[int]bool{post.VideoUploading: false, post.VideoProcessing: true, post.VideoPassed: true, post.VideoFailed: false,
		post.VideoFresh: true, post.VideoRefused: true} {
		video := we.addVideo(k, id, "v", post.VideoFresh)
		we.exec(`UPDATE videos SET status = ?, cover_key = 'current' WHERE id = ?`, status, video)
		seed(media.SegmentObject(we.parseUint(video), 0), stays)
		seed(media.CoverObject(we.parseUint(video), "current"), true)
		seed(media.CoverObject(we.parseUint(video), "replaced"), false)
	}
	picture := we.addVideo(k, we.paidPost(k, "picture", "f"), "p", post.VideoFresh)
	we.exec(`UPDATE videos SET picture = JSON_SET(picture, '$.key', 'current') WHERE id = ?`, picture)
	seed(media.PictureObject(we.parseUint(picture), "current"), true)
	seed(media.PictureObject(we.parseUint(picture), "replaced"), false)
	we.exec(`UPDATE posts SET front_key = 'current' WHERE id = ?`, id)
	seed(media.FrontObject(we.parseUint(id), "current"), true)
	seed(media.FrontObject(we.parseUint(id), "replaced"), false)
	we.exec(`UPDATE kols SET avatar_key = 'current' WHERE id = ?`, k.id)
	seed(media.AvatarObject(kol, "current"), true)
	seed(media.AvatarObject(kol, "replaced"), false)
	const nobody = 999_000_001
	for _, object := range []string{media.SegmentObject(nobody, 0), media.SegmentObject(nobody, 1), media.CoverObject(nobody, "x"), media.AvatarObject(nobody, "x"),
		media.PictureObject(nobody, "x"), media.FrontObject(nobody, "x")} {
		seed(object, false)
	}
	for _, object := range []string{"videos/what/0.ts", "covers/what/x.bin", "kols/what/x.bin", "pictures/what/x.bin", "fronts/what/x.bin"} {
		seed(object, true)
	}
	we.now = we.now.Add(24 * time.Hour) // not more than a day
	we.w.Cleanup(context.Background())
	we.now = we.now.Add(time.Second)
	for _, object := range []string{media.SegmentObject(nobody, 2), media.CoverObject(nobody, "young"), media.AvatarObject(nobody, "young"),
		media.PictureObject(nobody, "young"), media.FrontObject(nobody, "young")} {
		seed(object, true)
	}

	we.w.DeleteOrphans = false // the first two weeks: it only logs
	all := append(we.videos.Keys(""), we.static.Keys("")...)
	we.w.Cleanup(context.Background())
	if left := append(we.videos.Keys(""), we.static.Keys("")...); len(all) != 6*3+2+2+2+6+5+5 || !slices.Equal(left, all) {
		t.Fatalf("only logging, it left %d of %d objects", len(left), len(all))
	}
	we.w.DeleteOrphans = true
	we.w.Cleanup(context.Background())
	slices.Sort(segments)
	slices.Sort(static)
	if v, s := we.videos.Keys(""), we.static.Keys(""); !slices.Equal(v, segments) || !slices.Equal(s, static) {
		t.Fatalf("after the sweep:\n%v\nwant\n%v\nand\n%v\nwant\n%v", v, segments, s, static)
	}

	// More than 1000 at once look like a bug of ours: nothing is deleted, of whatever kind, and somebody has to look.
	logs := captureLog(t)
	for i := range 1001 {
		we.static.Seed(media.CoverObject(nobody, fmt.Sprint(i)), []byte("x"), we.now.Add(-25*time.Hour))
	}
	we.videos.Seed(media.SegmentObject(nobody, 0), []byte("x"), we.now.Add(-25*time.Hour))
	we.w.Cleanup(context.Background())
	alert := strings.Contains(logs.String(), "ALERT orphan sweep aborted")
	if v, s := len(we.videos.Keys("")), len(we.static.Keys("")); v != len(segments)+1 || s != len(static)+1001 || !alert {
		t.Fatalf("%d segments and %d other files left, somebody was told: %v", v, s, alert)
	}
}

// On the transcoder's own disk uploads go after a day without a byte, and what belongs to a job once that is not in the queue.
func TestRule_DailyCleanupOfDisk(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	id, video, version := we.unfilled(k)
	we.exec(`UPDATE videos SET status = 2 WHERE id = ?`, video)
	we.exec(`UPDATE versions SET status = 2 WHERE id = ?`, version)
	settled := we.addVideo(k, id, "v", post.VideoFresh)
	for name, age := range map[string]time.Duration{
		"tus/old": 25 * time.Hour, "tus/young": 23 * time.Hour, "work/image-old": 2 * time.Hour, "work/image-young": time.Minute,
		"originals/" + video: 0, "originals/p" + version: 0, "originals/" + settled: 0, "originals/p999000001": 0, "starts/999000001": 0,
	} {
		path, at := filepath.Join(we.w.Dir, name), we.now.Add(-age)
		if err := os.WriteFile(path, []byte("1"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	we.w.Cleanup(context.Background())
	for dir, want := range map[string][]string{"tus": {"young"}, "work": {"image-young"}, "originals": {video, "p" + version}, "starts": nil} {
		var left []string
		entries, _ := os.ReadDir(filepath.Join(we.w.Dir, dir))
		for _, e := range entries {
			left = append(left, e.Name())
		}
		if !slices.Equal(left, want) {
			t.Fatalf("%s/ holds %v, want %v", dir, left, want)
		}
	}
}

// It runs at four in the morning in Beijing, and not when the transcoder starts.
func TestRule_CleanupRunsAtFour(t *testing.T) {
	we := newWorkerEnv(t)
	we.static.Seed("posts/junk", []byte("x"), we.now.Add(-48*time.Hour))
	four := time.Date(2026, 12, 20, 20, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		now  time.Time
		runs bool
	}{{four, false}, {four.Add(-time.Minute), false}, {four.Add(-time.Millisecond), true}} {
		we.now = c.now
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		we.w.RunDaily(ctx)
		cancel()
		if ran := len(we.static.Keys("posts/")) == 0; ran != c.runs {
			t.Fatalf("at %v it ran: %v", c.now, ran)
		}
	}
}
