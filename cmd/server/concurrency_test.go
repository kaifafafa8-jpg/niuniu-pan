package main

import (
	"cmp"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/discover"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/drive"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/user"
)

// Two things at the same moment, and what must hold whatever comes first (contract "并发规则" and "两件事同时发生").

func kolCall(k kolAccount, method, path string, body any) call {
	return call{method: method, path: "/api/v1/kol" + path, token: k.token, body: body}
}

func (e *env) deskCall(method, path string, body any) call {
	e.t.Helper()
	return call{method: method, path: "/api/v1/review" + path, token: e.anyReviewer().token, body: body}
}

// The calls behind send, cancel, judge and an edit, from what the pages show now.
func (e *env) sendCall(k kolAccount, id string) call {
	e.t.Helper()
	return kolCall(k, "PUT", "/posts/"+id+"/sent", map[string]any{"sent": true, "from": e.post(k, id)["version"]})
}

func cancelCall(k kolAccount, id string) call {
	return kolCall(k, "PUT", "/posts/"+id+"/sent", map[string]any{"sent": false})
}

func (e *env) judgeCall(id string, grade int) call {
	e.t.Helper()
	return e.deskCall("PUT", "/queue/"+id, map[string]any{"stamp": e.item(id)["stamp"], "grade": grade, "reason": "画质差", "videos": map[string]string{}})
}

func (e *env) saveCall(k kolAccount, id, text string) call {
	e.t.Helper()
	return kolCall(k, "PUT", "/posts/"+id, map[string]any{"from": e.post(k, id)["version"], "text": text, "media_type": 0, "keep": []any{}})
}

func addCall(k kolAccount, id, key string) call {
	return kolCall(k, "POST", "/posts/"+id+"/videos", map[string]any{"key": key, "title": "v", "size_bytes": 1})
}

func orderCall(k kolAccount, id string, videos ...string) call {
	return kolCall(k, "PUT", "/posts/"+id+"/video-order", map[string]any{"video_ids": videos})
}

// stored is everything that the tables have of a post.
func (e *env) stored(q post.Queryer, id string) string {
	e.t.Helper()
	out := ""
	for _, query := range []string{`posts WHERE id = ?`, `versions WHERE post_id = ? ORDER BY id`, `videos WHERE post_id = ? ORDER BY id`,
		`verdicts WHERE post_id = ? ORDER BY id`, `user_saves WHERE post_id = ? ORDER BY user_id`,
		`purchases WHERE post_id = ? ORDER BY user_id`, `orders WHERE post_id = ? ORDER BY id`} {
		_, err := post.Each(context.Background(), q, `SELECT * FROM `+query, []any{id}, func(rows *sql.Rows, _ *int) error {
			columns, err := rows.Columns()
			row := make([]sql.NullString, len(columns))
			fields := make([]any, len(columns))
			for i := range row {
				fields[i] = &row[i]
			}
			if err == nil {
				err = rows.Scan(fields...)
			}
			for i, name := range columns {
				if row[i].Valid {
					out += fmt.Sprintf(" %s=%q", name, row[i].String)
				}
			}
			out += "\n"
			return err
		})
		if err != nil {
			e.t.Fatal(err)
		}
	}
	return out
}

// atOnce makes calls at the same moment.
func (e *env) atOnce(calls ...call) (statuses []int, answers []map[string]any) {
	e.t.Helper()
	statuses, answers = make([]int, len(calls)), make([]map[string]any, len(calls))
	var wg sync.WaitGroup
	for i, c := range calls {
		wg.Go(func() { statuses[i], answers[i] = e.do(c) })
	}
	wg.Wait()
	return statuses, answers
}

// beforeLock lets a write begin and something else be quicker at the lock on the post: do runs just before the next lock.
func beforeLock(db *faultDB, do func()) {
	var once atomic.Bool
	db.setFault(func(query string, _ []driver.NamedValue) (bool, error) {
		if strings.Contains(query, "FROM posts") && strings.HasSuffix(query, "FOR UPDATE") && once.CompareAndSwap(false, true) {
			do()
		}
		return true, nil
	})
}

// meanwhile does each of these over and over, until the function it returns is called.
func meanwhile(loops ...func()) (stop func()) {
	var over atomic.Bool
	var wg sync.WaitGroup
	for _, loop := range loops {
		wg.Go(func() {
			for !over.Load() {
				loop()
			}
		})
	}
	return func() { over.Store(true); wg.Wait() }
}

func TestRule_ClientKeys(t *testing.T) {
	e := newEnv(t)
	k, other := e.newKol(), e.newKol()
	idOf := func(out map[string]any, what string) string { return out[what].(map[string]any)["id"].(string) }

	made := kolCall(k, "POST", "/posts", map[string]any{"key": newKey(), "kind": "resource", "media": "video", "folder_name": "f", "text": "", "media_type": 1, "media_count": 2})
	id := idOf(e.must(made, http.StatusCreated), "post")
	e.exec(`UPDATE versions SET media = JSON_SET(media, '$[1]', JSON_OBJECT('key', ?, 'width', 1, 'height', 1)) WHERE post_id = ?`, newKey(), id)
	again := e.must(made, http.StatusCreated)
	if uploads := again["uploads"].([]any); idOf(again, "post") != id || len(uploads) != 2 || uploads[0] == nil || uploads[1] != nil {
		t.Fatalf("post %s made again: %v, want an upload for the first picture alone", id, again)
	}
	made.token = other.token // his keys have nothing to do with it
	if out := e.must(made, http.StatusCreated); idOf(out, "post") == id {
		t.Fatalf("a KOL got the post of another: %v", out)
	}

	id = e.kolFolder(k, "f")
	added := addCall(k, id, newKey())
	video := idOf(e.must(added, http.StatusCreated), "video")
	if out := e.must(added, http.StatusCreated); idOf(out, "video") != video || out["upload"] == nil {
		t.Fatalf("video %s added again: %v", video, out)
	}
	e.becomes(video, post.VideoFresh)
	e.send(k, id)
	if out := e.must(added, http.StatusCreated); idOf(out, "video") != video || out["upload"] != nil {
		t.Fatalf("video %s added again while it waits: %v", video, out)
	}
	e.must(addCall(k, id, newKey()), http.StatusConflict)
	if n := e.rows(`SELECT id FROM videos WHERE post_id = ?`, id); n != 1 {
		t.Fatalf("%d videos", n)
	}

	e.cancel(k, id)
	for range 10 {
		key := newKey()
		for what, c := range map[string]call{
			"post":  kolCall(k, "POST", "/posts", map[string]any{"key": key, "kind": "resource", "media": "video", "folder_name": "f", "text": "x", "media_type": 0, "media_count": 0}),
			"video": addCall(k, id, key),
		} {
			statuses, out := e.atOnce(c, c, c)
			if !slices.Equal(statuses, []int{201, 201, 201}) || idOf(out[0], what) != idOf(out[1], what) || idOf(out[0], what) != idOf(out[2], what) {
				t.Fatalf("three times at once: %v %v", statuses, out)
			}
			if n := e.rows(`SELECT id FROM `+what+`s WHERE client_key = ?`, key); n != 1 {
				t.Fatalf("%d %ss", n, what)
			}
		}
	}
}

// Every write of the table, with the transcoder's, on the last posts of one KOL, which are neighbours in every index. None may
// be the victim of a deadlock: that would be a 500 for somebody, or a lost step of the transcoder.
func TestRule_NoDeadlock(t *testing.T) {
	e := newEnv(t)
	k, boss := e.newKol(), e.newStaff("admin")
	buyer := e.createUser()
	kol, fan, reviewer := e.parseUint(k.id), e.parseUint(buyer.id), e.parseUint(e.anyReviewer().id)
	before := e.text(`SELECT COALESCE(MAX(id), 0) FROM versions`)
	ctx, s, why := context.Background(), e.posts, "x"
	users, drives, discovers := &user.Store{DB: testDB}, &drive.Store{DB: testDB}, &discover.Store{DB: testDB}
	price, name := 9, "g"
	kinds := []post.New{{Kind: post.Resource, FolderMedia: post.OfVideos, FolderName: "f"}, {Kind: post.Paid, FolderMedia: post.OfVideos, FolderName: "f", Price: &price},
		{Kind: post.Plain}, {Kind: post.Paid, FolderMedia: post.OfPictures, FolderName: "f", Price: &price}}
	var turn atomic.Uint32 // the kinds take turns, so that the last four posts are one of each
	// by is a call as the user makes it; 404 is a refusal.
	by := func(method, path string) error {
		if w := e.raw(call{method: method, path: "/api/v1/" + path, token: buyer.token}); w.Code == http.StatusNotFound {
			return httpx.ErrNotFound
		} else if w.Code >= 300 {
			return fmt.Errorf("%s %s = %d %s", method, path, w.Code, w.Body)
		}
		return nil
	}
	errOf := func(_ any, err error) error { return err }
	video := func(p *post.Post) uint64 { // any one, 0 if there is none
		if len(p.Videos) == 0 {
			return 0
		}
		return p.Videos[rand.IntN(len(p.Videos))].ID
	}
	judge := func(p *post.Post, grade int, marks map[uint64]string) error {
		if p.SentAt == nil {
			return httpx.ErrInvalidState
		}
		return s.Judge(ctx, reviewer, p.ID, p.Stamp(*p.SentAt), grade, &why, marks)
	}
	writes := map[string]func(p *post.Post) error{
		"K1 post": func(p *post.Post) error {
			if rand.IntN(12) > 0 { // or the posts would not live long enough for the rest
				return httpx.ErrInvalidState
			}
			return errOf(s.Create(ctx, kol, newKey(), kinds[turn.Add(1)%4], post.Content{Text: "x"}))
		},
		"K2 save a text":  func(p *post.Post) error { return errOf(s.Save(ctx, kol, p.ID, p.W().ID, "x", 0, nil)) },
		"K2 save a film":  func(p *post.Post) error { return errOf(s.Save(ctx, kol, p.ID, p.W().ID, "", 2, []*int{nil})) },
		"K3 drop":         func(p *post.Post) error { return errOf(s.DropDraft(ctx, kol, p.ID)) },
		"K4 send":         func(p *post.Post) error { return errOf(s.Send(ctx, kol, p.ID, p.W().ID)) },
		"K5 cancel":       func(p *post.Post) error { return errOf(s.Cancel(ctx, kol, p.ID)) },
		"K6 delete":       func(p *post.Post) error { return s.Delete(ctx, kol, p.ID) },
		"K7 hide":         func(p *post.Post) error { return errOf(s.SetHidden(ctx, kol, p.ID, !p.Hidden)) },
		"K8 pin":          func(p *post.Post) error { return errOf(s.SetPinned(ctx, kol, p.ID, p.PinnedAt == 0)) },
		"K9 rename":       func(p *post.Post) error { return errOf(s.Change(ctx, kol, p.ID, &name, nil)) },
		"K10 add a video": func(p *post.Post) error { _, _, err := s.AddVideo(ctx, kol, p.ID, newKey(), "v", 1); return err },
		"K11 delete one":  func(p *post.Post) error { return s.DeleteVideo(ctx, kol, video(p)) },
		"K12 rename one":  func(p *post.Post) error { return errOf(s.RenameVideo(ctx, kol, video(p), "w")) },
		"K12 order": func(p *post.Post) error {
			var ids []uint64
			for _, v := range slices.Backward(p.Videos) {
				ids = append(ids, v.ID)
			}
			return s.SetVideoOrder(ctx, kol, p.ID, ids)
		},
		"K13 price": func(p *post.Post) error { return errOf(s.Change(ctx, kol, p.ID, nil, &price)) },
		"K14 shelf": func(p *post.Post) error {
			paid, err := post.Shelf(ctx, testDB, kol)
			if err != nil || len(paid) < 2 {
				return cmp.Or(err, error(httpx.ErrInvalidState))
			}
			var ids []uint64
			for _, p := range slices.Backward(paid) {
				ids = append(ids, p.ID)
			}
			return s.SetShelf(ctx, kol, ids)
		},
		"R1 refuse":     func(p *post.Post) error { return judge(p, 0, map[uint64]string{video(p): why}) },
		"R1 pass":       func(p *post.Post) error { return judge(p, 3, nil) },
		"R2 grade":      func(p *post.Post) error { return s.Regrade(ctx, reviewer, p.ID, 1+rand.IntN(3)) },
		"R3 take down":  func(p *post.Post) error { return s.TakeDown(ctx, reviewer, p.ID, why) },
		"R4 put back":   func(p *post.Post) error { return s.PutBack(ctx, reviewer, p.ID) },
		"R5 refuse one": func(p *post.Post) error { return s.JudgeVideo(ctx, reviewer, video(p), &why) },
		"R5 let it in":  func(p *post.Post) error { return s.JudgeVideo(ctx, reviewer, video(p), nil) },
		"R6 undo": func(p *post.Post) error {
			if err := judge(p, 0, nil); err != nil {
				return err
			}
			return s.Undo(ctx, reviewer, e.parseUint(e.text(`SELECT COALESCE(MAX(id), 0) FROM verdicts WHERE post_id = ? AND action = 1`, p.ID)))
		},
		"V1 cancel the dead": func(p *post.Post) error { return s.CancelDead(ctx) },
		"A1 stop": func(p *post.Post) error {
			for _, stopped := range []bool{true, false} {
				e.staffDo("admin", boss, "PUT", "/kols/"+k.id+"/stopped", map[string]any{"stopped": stopped, "hide_posts": stopped}, http.StatusNoContent)
			}
			return nil
		},
		"U1 save":           func(p *post.Post) error { return drives.Save(ctx, fan, p.ID, e.now) },
		"U2 open":           func(p *post.Post) error { return by("GET", fmt.Sprintf("saves/%d/videos", p.ID)) },
		"U2 open, bought":   func(p *post.Post) error { return by("GET", fmt.Sprintf("purchases/%d/videos", p.ID)) },
		"U2 open a page":    func(p *post.Post) error { return discovers.MarkSeen(ctx, fan, kol) },
		"U3 follow":         func(p *post.Post) error { return discovers.Follow(ctx, fan, kol, e.now) },
		"U3 pin a purchase": func(p *post.Post) error { return by("PUT", fmt.Sprintf("purchases/%d/pin", p.ID)) },
		"U3 pin a KOL":      func(p *post.Post) error { return by("PUT", "purchases/kols/"+k.id+"/pin") },
		"U5 settle": func(p *post.Post) error {
			if p.Kind != post.Paid {
				return httpx.ErrNotFound
			}
			return users.Settle(ctx, e.exec(`INSERT INTO orders (user_id, post_id, fen, created_at) VALUES (?, ?, 900, ?)`, fan, p.ID, e.now), 900, e.now)
		},
		"U5 give": func(p *post.Post) error {
			err := users.Give(ctx, fan, p.ID, e.now)
			if errors.Is(err, user.ErrNotForSale) {
				return httpx.ErrInvalidState
			} else if errors.Is(err, user.ErrHas) { // it has tried to write the row, which is what counts here
				return nil
			}
			return err
		},
	}
	transcoder := func() {
		for _, step := range []struct {
			table string
			from  int
			set   string
		}{
			{"videos", post.VideoUploading, `status = 2`},
			{"videos", post.VideoProcessing, `status = IF(RAND() < .2, 4, 5)`},
			{"videos", post.VideoPassed, `cover_key = 'c'`},
			{"posts", 0, `front_key = UUID_SHORT()`},
			{"versions", post.Uploading, `status = 2`},
			{"versions", post.Processing, `status = IF(RAND() < .2, 3, 4), media = '[{"key": "k", "width": 1, "height": 1}]'`},
		} {
			where, args := ` AND status = ?`, []any{step.from}
			if step.table == "posts" {
				where, args = ` AND kol_id = ?`, []any{kol}
			}
			rows, err := post.Each(ctx, testDB, `SELECT id FROM `+step.table+` WHERE TRUE`+where, args,
				func(rows *sql.Rows, id *uint64) error { return rows.Scan(id) })
			for _, id := range rows {
				if err == nil && step.table == "posts" {
					_, err = testDB.Exec(`UPDATE posts SET `+step.set+` WHERE id = ?`, *id)
				} else if err == nil {
					_, err = testDB.Exec(`UPDATE `+step.table+` SET `+step.set+` WHERE id = ? AND status = ?`, *id, step.from)
				}
			}
			if err != nil {
				t.Errorf("the transcoder: %v", err)
			}
		}
	}

	e.published(k, "v")
	e.onSale(k, "v") // K14 needs two that are online
	e.onSale(k, "v")
	var mu sync.Mutex
	done, deadline := map[string]int{}, time.Now().Add(2*time.Minute)
	enough := func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(done) == len(writes) && slices.Min(slices.Collect(maps.Values(done))) >= 5 || time.Now().After(deadline) || t.Failed()
	}
	stop := meanwhile(transcoder, transcoder)
	names := slices.Collect(maps.Keys(writes))
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for !enough() {
				posts, err := post.Load(ctx, testDB, `p.kol_id = ? ORDER BY p.id DESC LIMIT 4`, kol)
				name := names[rand.IntN(len(names))]
				if len(posts) == 0 {
					name, posts = "K1 post", []*post.Post{nil}
				}
				if err == nil {
					err = writes[name](posts[rand.IntN(len(posts))])
				}
				var refused *httpx.AppError
				if err == nil {
					mu.Lock()
					done[name]++
					mu.Unlock()
				} else if !errors.As(err, &refused) {
					t.Errorf("%s: %v", name, err)
				}
			}
		})
	}
	wg.Wait()
	stop()
	t.Log(done)
	if time.Now().After(deadline) {
		t.Fatal("not every write has worked five times in two minutes")
	}
	if n := e.rows(`SELECT v.id FROM versions v WHERE v.id > ? AND NOT EXISTS (SELECT 1 FROM posts WHERE v.id IN (live_id, draft_id) AND id = v.post_id)`, before); n > 0 {
		t.Errorf("%d versions that no post has", n)
	}
	if n := e.rows(`SELECT id FROM posts p WHERE kol_id = ?
		AND (SELECT COUNT(*) FROM versions WHERE id IN (p.live_id, p.draft_id)) <> (live_id IS NOT NULL) + (draft_id IS NOT NULL)`, kol); n > 0 {
		t.Errorf("%d posts without their version", n)
	}
	if n := e.rows(`SELECT id FROM videos WHERE kol_id = ? AND post_id NOT IN (SELECT id FROM posts)`, kol); n > 0 {
		t.Errorf("%d videos without a post", n)
	}
}

// Every write that is about a post waits for whoever holds it, and goes by what it finds then. Another write comes first here
// and leaves nothing to do for this one, which would have done something had it read before the lock.
func TestRule_WritesLockPostFirst(t *testing.T) {
	e := newEnv(t)
	k, user, saver := e.newKol(), e.createUser(), e.createUser()
	draft := func() string { id := e.kolFolder(k, "f"); e.addVideo(k, id, "v", post.VideoFresh); return id }
	sent := func() string { id := draft(); e.send(k, id); return id }
	online := func() string { id, _ := e.published(k, "v"); e.save(saver, id); return id }
	edited := func() string { id := online(); e.edit(k, id, "x", 0, []any{}); return id }
	down := func() string { id := online(); e.takeDown(id); return id }
	refused := func() string { id := sent(); e.judge(id, 0, nil); return id }
	paid := func() string { // the only one that is not hidden
		e.exec(`UPDATE posts SET hidden = TRUE WHERE kol_id = ? AND kind = 3`, k.id)
		id := e.paidPost(k, "video", "p")
		e.addVideo(k, id, "v", post.VideoFresh)
		e.pass(k, id)
		return id
	}
	video := func(id string) string { return e.text(`SELECT id FROM videos WHERE post_id = ?`, id) }
	saveFor := func(u account) func(id string) call {
		return func(id string) call {
			return call{method: "POST", path: "/api/v1/saves", token: u.token, body: map[string]string{"folder_id": id}}
		}
	}
	verdict := func(reason any) func(id string) call {
		return func(id string) call {
			return e.deskCall("PUT", "/videos/"+video(id)+"/verdict", map[string]any{"reason": reason})
		}
	}
	const (
		isSent    = `UPDATE posts SET sent_at = '2026-12-20 13:00:00' WHERE id = ?`
		cancelled = `UPDATE posts SET sent_at = NULL WHERE id = ?`
		deleted   = `DELETE FROM posts WHERE id = ?`
		isDown    = `UPDATE posts SET down_reason = '侵权' WHERE id = ?`
		isBack    = `UPDATE posts SET down_reason = NULL WHERE id = ?`
		noVideo   = `DELETE FROM videos WHERE post_id = ?`
	)
	for name, c := range map[string]struct {
		post  func() string
		write func(id string) call
		first string
		want  int
	}{
		"K2 save":           {draft, func(id string) call { return e.saveCall(k, id, "later") }, isSent, http.StatusConflict},
		"K3 drop the draft": {edited, func(id string) call { return kolCall(k, "DELETE", "/posts/"+id+"/draft", nil) }, isSent, http.StatusConflict},
		"K4 send":           {draft, func(id string) call { return e.sendCall(k, id) }, noVideo, http.StatusConflict},
		"K5 cancel":         {sent, func(id string) call { return cancelCall(k, id) }, cancelled, http.StatusOK},
		"K6 delete":         {draft, func(id string) call { return kolCall(k, "DELETE", "/posts/"+id, nil) }, isSent, http.StatusConflict},
		"K7 hide":           {online, func(id string) call { return kolCall(k, "PUT", "/posts/"+id+"/hidden", map[string]any{"hidden": true}) }, deleted, http.StatusNotFound},
		"K8 pin": {online, func(id string) call { return kolCall(k, "PUT", "/posts/"+id+"/pinned", map[string]any{"pinned": true}) },
			`UPDATE posts SET pinned_at = 5 WHERE id = ?`, http.StatusOK},
		"K9 rename": {online, func(id string) call { return kolCall(k, "PATCH", "/posts/"+id, map[string]any{"folder_name": "g"}) }, deleted, http.StatusNotFound},
		"K13 price": {paid, func(id string) call { return kolCall(k, "PATCH", "/posts/"+id, map[string]any{"price": 9}) }, deleted, http.StatusNotFound},
		"K14 shelf": {paid, func(id string) call {
			return kolCall(k, "PUT", "/paid-order", map[string]any{"post_ids": []string{id}})
		},
			`UPDATE posts SET hidden = TRUE WHERE id = ?`, http.StatusConflict},
		"K10 add a video":     {draft, func(id string) call { return addCall(k, id, newKey()) }, isSent, http.StatusConflict},
		"K11 delete a video":  {draft, func(id string) call { return kolCall(k, "DELETE", "/videos/"+video(id), nil) }, isSent, http.StatusConflict},
		"K11 delete it twice": {draft, func(id string) call { return kolCall(k, "DELETE", "/videos/"+video(id), nil) }, noVideo, http.StatusNotFound},
		"K12 rename a video": {online, func(id string) call { return kolCall(k, "PATCH", "/videos/"+video(id), map[string]any{"title": "w"}) },
			`UPDATE videos SET status = 6, reason = 'x' WHERE post_id = ?`, http.StatusConflict},
		"K12 order the videos": {online, func(id string) call { return orderCall(k, id, video(id)) }, noVideo, http.StatusConflict},
		"R1 judge":             {sent, func(id string) call { return e.judgeCall(id, 3) }, cancelled, http.StatusConflict},
		"R2 grade":             {online, func(id string) call { return e.deskCall("PUT", "/posts/"+id+"/grade", map[string]any{"grade": 1}) }, deleted, http.StatusNotFound},
		"R3 take down":         {online, func(id string) call { return e.deskCall("PUT", "/posts/"+id+"/down", map[string]any{"reason": "x"}) }, isDown, http.StatusConflict},
		"R4 put back":          {down, func(id string) call { return e.deskCall("PUT", "/posts/"+id+"/down", map[string]any{"reason": nil}) }, isBack, http.StatusConflict},
		"R5 refuse a video":    {online, verdict("抖动"), `UPDATE videos SET status = 6, reason = 'x' WHERE post_id = ?`, http.StatusConflict},
		"R6 undo": {refused, func(id string) call {
			return e.deskCall("POST", "/verdicts/"+e.refusal(id)["id"].(string)+"/undo", nil)
		}, isSent, http.StatusConflict},
		"U1 save, hidden":           {online, saveFor(user), `UPDATE posts SET hidden = TRUE WHERE id = ?`, http.StatusNotFound},
		"U1 save, taken down":       {online, saveFor(user), isDown, http.StatusNotFound},
		"U1 save again, taken down": {online, saveFor(saver), isDown, http.StatusNotFound},
	} {
		id, before := c.post(), ""
		t.Log(name)
		status, out := e.race(id, "FOR UPDATE", c.write(id), func(tx *sql.Tx) {
			if _, err := tx.Exec(c.first, id); err != nil {
				t.Fatal(err)
			}
			before = e.stored(tx, id)
		})
		if after := e.stored(testDB, id); status != c.want || after != before {
			t.Errorf("%s = %d %v, want %d; before it\n%s after it\n%s", name, status, out, c.want, before, after)
		}
	}
}

// What goes to the reviewers is what the KOL saw when he sent it in, whatever he saves in another window at the same moment.
func TestRule_SubmitVsSave(t *testing.T) {
	e := newEnv(t)
	db, k := newFaultDB(t), e.newKol()
	e.serve(db.DB)
	draft := e.kolFolder(k, "never online")
	e.addVideo(k, draft, "v", post.VideoFresh)
	edited, _ := e.published(k, "v")
	e.edit(k, edited, "edited", 0, []any{})
	online, _ := e.published(k, "v")
	e.addVideo(k, online, "new", post.VideoFresh)
	for _, id := range []string{draft, edited, online} {
		seen := e.post(k, id)["version"]
		send, save := e.sendCall(k, id), e.saveCall(k, id, "later")
		beforeLock(db, func() { e.must(send, http.StatusOK) })
		e.must(save, http.StatusConflict)
		if p := e.post(k, id); p["sent_at"] == nil || p["version"] != seen {
			t.Fatalf("sent in version %v, then saved: %v", seen, p)
		}
		e.cancel(k, id)
		beforeLock(db, func() { e.must(save, http.StatusOK) })
		e.must(send, http.StatusConflict)
		if p := e.post(k, id); p["sent_at"] != nil || p["version"] == seen {
			t.Fatalf("saved over version %v, then sent in: %v", seen, p)
		}
	}
}

// Whichever comes second does nothing: a verdict on what was cancelled is refused, and there is nothing left to cancel after a
// verdict.
func TestRule_CancelVsVerdict(t *testing.T) {
	e := newEnv(t)
	db, k := newFaultDB(t), e.newKol()
	e.serve(db.DB)
	for grade, list := range []string{"rejected", "published"} {
		id := e.kolFolder(k, "f")
		e.addVideo(k, id, "v", post.VideoFresh)
		e.send(k, id)
		beforeLock(db, func() { e.cancel(k, id) })
		e.must(e.judgeCall(id, grade), http.StatusConflict)
		if p := e.post(k, id); p["list"] != "draft" || e.rows(`SELECT id FROM verdicts WHERE post_id = ?`, id) != 0 {
			t.Fatalf("cancelled, then judged %d: %v", grade, p)
		}
		e.send(k, id)
		verdict := e.judgeCall(id, grade)
		beforeLock(db, func() { e.must(verdict, http.StatusNoContent) })
		e.cancel(k, id)
		if p := e.post(k, id); p["list"] != list || e.rows(`SELECT id FROM verdicts WHERE post_id = ?`, id) != 1 {
			t.Fatalf("judged %d, then cancelled: %v", grade, p)
		}
	}
}

func TestRule_TwoReviewersOneVerdict(t *testing.T) {
	e := newEnv(t)
	k, other := e.newKol(), e.newStaff("review")
	for range 20 {
		id := e.kolFolder(k, "f")
		e.addVideo(k, id, "v", post.VideoFresh)
		e.send(k, id)
		pass, refuse := e.judgeCall(id, 1), e.judgeCall(id, 0)
		refuse.token = other.token
		statuses, _ := e.atOnce(pass, refuse)
		list := map[int]string{http.StatusNoContent: "published", http.StatusConflict: "rejected"}[statuses[0]]
		if statuses[0]+statuses[1] != http.StatusNoContent+http.StatusConflict || e.post(k, id)["list"] != list {
			t.Fatalf("statuses %v, the post is %v", statuses, e.post(k, id)["list"])
		}
		if n := e.rows(`SELECT id FROM verdicts WHERE post_id = ?`, id); n != 1 {
			t.Fatalf("%d verdicts", n)
		}
	}
}

func TestRule_UndoKeepsLaterVerdict(t *testing.T) {
	s := newScene(t)
	id := s.kolFolder(s.k, "f")
	var videos []string
	for _, title := range []string{"again", "back", "alone", "unmarked"} {
		videos = append(videos, s.addVideo(s.k, id, title, post.VideoFresh))
	}
	s.send(s.k, id)
	s.judge(id, 0, map[string]string{videos[0]: "first", videos[1]: "first", videos[2]: "first"})
	s.judgeVideo(videos[0], nil, http.StatusNoContent)
	s.judgeVideo(videos[0], "later", http.StatusNoContent)
	s.judgeVideo(videos[1], nil, http.StatusNoContent)
	s.undo(id, http.StatusNoContent)
	s.expect(id, "", "new text again:refused(later) back:passed alone:fresh unmarked:fresh", "")
}

// Somebody who opens, saves or follows where there is no video to see has seen none: the first one is news to him.
func TestRule_NothingToSee(t *testing.T) {
	s := newScene(t)
	id, videos := s.published(s.k, "old")
	s.kolDo(s.k, "DELETE", "/videos/"+videos[0], nil, http.StatusNoContent)
	s.save(s.saver, id)
	if list := s.open(s.saver, id); len(list) != 0 {
		t.Fatalf("an empty folder has %v", list)
	}
	s.kolPage(s.fan, s.k)
	s.follow(s.guest, s.k)
	s.expect(id, "", "", "card=text folder=")
	s.addVideo(s.k, id, "first", post.VideoFresh)
	s.pass(s.k, id)
	s.expect(id, "", "", "card=text folder=first update dot")
	if !s.dot(s.guest) {
		t.Fatal("no red dot for who followed before the first video")
	}
}

// A submission that nobody will ever be able to judge is as good as cancelled, and the minute's check cancels it. Only those.
func TestRule_DeadSubmission(t *testing.T) {
	s := newScene(t)
	db := newFaultDB(t)
	s.serve(db.DB)
	film := func(id string, status int) {
		s.exec(`UPDATE versions SET status = ? WHERE id = (SELECT draft_id FROM posts WHERE id = ?)`, status, id)
	}
	// Each is sent in with something that is still in work: all he sent in is a video, or a film along with a video that is ready.
	video := func(id string) (string, func(status int)) {
		v := s.addVideo(s.k, id, "v", post.VideoProcessing)
		s.send(s.k, id)
		return id, func(status int) { s.becomes(v, status) }
	}
	withFilm := func() (string, func(status int)) {
		saved, _ := s.kolPost(s.k, "f", "text", 2, 1)
		id := saved["id"].(string)
		s.addVideo(s.k, id, "v", post.VideoFresh)
		film(id, post.Processing)
		s.send(s.k, id)
		return id, func(status int) { film(id, status) }
	}
	for name, c := range map[string]struct {
		make         func() (id string, becomes func(status int))
		failed, done int
		kol          string
	}{
		"nothing to judge, never online": {func() (string, func(int)) { return video(s.kolFolder(s.k, "f")) }, post.VideoFailed, post.VideoFresh,
			"waiting red waiting nothing draft=text v:failed"},
		"nothing to judge, online": {func() (string, func(int)) { id, _ := s.published(s.k, "old"); return video(id) }, post.VideoFailed, post.VideoFresh,
			"published red waiting nothing live=text old:passed v:failed"},
		"its own film is broken": {withFilm, post.Failed, post.Complete, "waiting red waiting own_failed draft=text v:fresh"},
	} {
		t.Log(name)
		id, becomes := c.make()
		processing := s.stored(testDB, id)
		s.cancelDead()
		s.is("still processing", s.stored(testDB, id), processing)
		becomes(c.failed)
		s.expect(id, c.kol, "-", "")
		s.cancel(s.k, id)
		cancelled := s.stored(testDB, id)
		s.exec(`UPDATE posts SET sent_at = ? WHERE id = ?`, s.now, id)
		s.cancelDead()
		s.is("cancelled by the server", s.stored(testDB, id), cancelled)

		// While the check waits for the post, a reviewer takes it down: now there is something to judge.
		if s.post(s.k, id)["live"] != nil {
			s.exec(`UPDATE posts SET sent_at = ? WHERE id = ?`, s.now, id)
			beforeLock(db, func() { s.takeDown(id) })
			s.cancelDead()
			s.expect(id, "", "change text down=侵权 old:passed", "")
		}

		for range 10 { // the last step of the transcoder, the check and the KOL, all at once
			for status, waits := range map[int]bool{c.failed: false, c.done: true} {
				id, becomes := c.make()
				race := []func(){func() { becomes(status) }, s.cancelDead, s.cancelDead}
				if !waits {
					race = append(race, func() { s.cancel(s.k, id) })
				}
				var wg sync.WaitGroup
				for _, do := range race {
					wg.Go(do)
				}
				wg.Wait()
				s.cancelDead()
				if s.post(s.k, id)["sent_at"] != nil != waits {
					t.Fatalf("became %d: %v", status, s.post(s.k, id))
				}
			}
		}
	}

	waiting, _ := video(s.kolFolder(s.k, "f"))
	s.exec(`UPDATE videos SET status = ? WHERE post_id = ?`, post.VideoFresh, waiting)
	before := s.stored(testDB, waiting)
	s.exec(`UPDATE kols SET stopped = TRUE WHERE id = ?`, s.k.id)
	s.cancelDead()
	s.is("there is something to judge once the KOL is back", s.stored(testDB, waiting), before)
}

// Stopping a KOL writes his own row and nothing else.
func TestAC88_StopTouchesNoPost(t *testing.T) {
	s := newScene(t)
	boss := s.newStaff("admin")
	stop := func(k kolAccount, stopped bool) call {
		return call{method: "PUT", path: "/api/v1/admin/kols/" + k.id + "/stopped", token: boss.token, body: map[string]any{"stopped": stopped, "hide_posts": stopped}}
	}
	online, _ := s.published(s.k, "v")
	s.save(s.saver, online)
	hidden, _ := s.published(s.k, "v")
	s.hide(s.k, hidden, true)
	down, _ := s.published(s.k, "v")
	s.takeDown(down)
	waiting := s.kolFolder(s.k, "f")
	s.addVideo(s.k, waiting, "v", post.VideoFresh)
	s.send(s.k, waiting)
	posts := func() (all string) {
		for _, id := range []string{online, hidden, down, waiting} {
			all += s.stored(testDB, id)
		}
		return all
	}
	before := posts()
	s.must(stop(s.k, true), http.StatusNoContent)
	s.is("stopped", posts(), before)
	s.is("the queue", s.queue(), "")
	s.expect(online, "", "", "no card folder=v")
	s.must(stop(s.k, false), http.StatusNoContent)
	s.is("back", posts(), before)
	s.is("the queue", s.queue(), waiting)
	s.is("his page", ids(s.kolFeed(s.k), "id"), online)

	for range 10 {
		k := s.newKol()
		id := s.kolFolder(k, "f")
		s.addVideo(k, id, "v", post.VideoFresh)
		s.send(k, id)
		statuses, _ := s.atOnce(stop(k, true), s.judgeCall(id, 3))
		live := map[int]int{http.StatusNoContent: 1, http.StatusConflict: 0}[statuses[1]]
		if statuses[0] != http.StatusNoContent || s.rows(`SELECT id FROM posts WHERE id = ? AND live_id IS NOT NULL`, id) != live {
			t.Fatalf("stopped %d, judged %d: %s", statuses[0], statuses[1], s.stored(testDB, id))
		}
		if feed := s.kolFeed(k); len(feed) > 0 {
			t.Fatalf("judged %d: users see %v", statuses[1], feed)
		}
	}
}

// A pass that fails at any of its statements has done nothing. One that is done but whose answer is lost has put the new
// version online, and deletes no file of it.
func TestRule_LostVerdictAnswer(t *testing.T) {
	e := newEnv(t)
	db, k := newFaultDB(t), e.newKol()
	e.serve(db.DB)
	saved, _ := e.kolPost(k, "f", "old", 1, 2)
	id := saved["id"].(string)
	e.fill(id)
	e.addVideo(k, id, "v", post.VideoFresh)
	e.pass(k, id)
	e.edit(k, id, "new", 1, []any{0, nil}) // one picture stays, another goes, a third comes
	e.fill(id)
	e.addVideo(k, id, "w", post.VideoFresh)
	e.send(k, id)
	verdict := e.judgeCall(id, 1)
	state := func() string {
		return e.stored(testDB, id) + e.text(`SELECT COUNT(*) FROM logs`) + strings.Join(e.static.Keys(""), " ")
	}
	before := state()
	for n, last := 1, ""; last != "COMMIT"; n++ {
		count := 0
		db.setFault(func(query string, _ []driver.NamedValue) (bool, error) {
			if count++; count != n {
				return true, nil
			}
			last = query
			return false, errConnLost
		})
		e.must(verdict, http.StatusInternalServerError)
		if after := state(); after != before {
			t.Fatalf("failed at %s:\n%s\nbefore it\n%s", last, after, before)
		}
	}

	db.setFault(failOnce(commit, true))
	e.must(verdict, http.StatusInternalServerError)
	time.Sleep(50 * time.Millisecond) // for the files, which are deleted off the request
	p := e.post(k, id)
	if p["list"] != "published" || p["draft"] != nil || p["live"].(map[string]any)["text"] != "new" {
		t.Fatalf("done, but the answer was lost: %v", p)
	}
	card := e.kolFeed(k)[0]
	for _, address := range slices.Concat(card["image_urls"].([]any), card["image_small_urls"].([]any)) {
		if e.picture(address) == nil {
			t.Fatalf("%v is gone", address)
		}
	}
	e.must(verdict, http.StatusConflict)
}

// Whatever comes in while a folder or the page of a KOL is being opened was either shown or is still marked as new; and
// of two openings the later one counts, whichever is done first.
func TestRule_UpdateMarkWhileOpening(t *testing.T) {
	s := newScene(t)
	db := newFaultDB(t)
	s.serve(db.DB)
	id, _ := s.published(s.k, "v")
	s.save(s.saver, id)
	comes := func() { // a new video
		s.wait()
		s.addVideo(s.k, id, "new", post.VideoFresh)
		s.pass(s.k, id)
	}
	// before does something in the middle of a request, once: before its n-th statement, or the first that begins like this.
	before := func(n int, begins string, do func()) (done *bool) {
		count, done := 0, new(bool)
		db.setFault(func(query string, _ []driver.NamedValue) (bool, error) {
			if count++; !*done && (count == n || begins != "" && strings.HasPrefix(query, begins)) {
				*done = true
				do()
			}
			return true, nil
		})
		return done
	}
	marked := func() bool { return strings.Contains(s.usersSee(id), "update") }

	for n := 1; ; n++ {
		done := before(n, "", comes)
		shown := len(s.open(s.saver, id))
		if !*done {
			break
		}
		if all := s.rows(`SELECT id FROM videos WHERE post_id = ?`, id); shown < all && !marked() {
			t.Fatalf("a video came before statement %d: %d of %d shown, and no mark", n, shown, all)
		}
		s.open(s.saver, id)
	}
	before(0, "UPDATE follows", comes)
	s.kolPage(s.fan, s.k)
	if !s.dot(s.fan) {
		t.Fatal("a video came while the page of the KOL was opened: no red dot")
	}

	before(0, "UPDATE user_saves", func() { comes(); s.open(s.saver, id) })
	s.open(s.saver, id)
	if marked() {
		t.Fatal("he has opened the folder since the last video")
	}
	before(0, "UPDATE follows", func() { comes(); s.kolPage(s.fan, s.k) })
	s.kolPage(s.fan, s.k)
	if s.dot(s.fan) {
		t.Fatal("he has opened the page of the KOL since the last video")
	}
}

func TestRule_VideoOrderMustMatchFolder(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	id := e.kolFolder(k, "f")
	v1, v2 := e.addVideo(k, id, "v1", post.VideoFresh), e.addVideo(k, id, "v2", post.VideoFailed)
	elsewhere := e.addVideo(k, e.kolFolder(k, "g"), "v", post.VideoFresh)
	before := e.stored(testDB, id)
	refused := func(c call, status int, code, field string) {
		t.Helper()
		st, out := e.do(c)
		expectErr(t, st, out, status, code)
		if got, _ := out["error"].(map[string]any)["field"].(string); got != field {
			t.Fatalf("%v: field %q, want %q", c.body, got, field)
		}
		if after := e.stored(testDB, id); after != before {
			t.Fatalf("%v changed\n%s to\n%s", c.body, before, after)
		}
	}
	for _, list := range [][]string{{}, {v2}, {v2, v2}, {v2, v1, v1}, {v2, elsewhere}, {v2, v1, elsewhere}, {v2, v1, "999999999"}} {
		refused(orderCall(k, id, list...), http.StatusConflict, "INVALID_STATE", "")
	}
	for _, body := range []string{`{}`, `{"video_ids":null}`, `{"video_ids":"1,2"}`, `{"video_ids":[1,2]}`, `{"video_ids":["1",null]}`,
		`{"video_ids":["1","x"]}`, `{"video_ids":["-1"]}`, `{"video_ids":{"a":"1"}}`} {
		refused(kolCall(k, "PUT", "/posts/"+id+"/video-order", json.RawMessage(body)), http.StatusBadRequest, "INVALID_ARGUMENT", "video_ids")
	}
	refused(orderCall(e.newKol(), id, v2, v1), http.StatusNotFound, "NOT_FOUND", "")

	e.must(orderCall(k, id, v2, v1), http.StatusNoContent)
	if got := ids(e.list(k.token, "/api/v1/kol/posts/"+id+"/videos"), "id"); got != v2+","+v1 {
		t.Fatalf("the order is %s", got)
	}
	e.must(orderCall(k, e.kolFolder(k, "empty"), []string{}...), http.StatusNoContent)
}

// The order fits 32KB, like a new post: about 2500 videos with ids of 10 digits.
func TestRule_VideoOrderBodyLimit(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	id := e.kolFolder(k, "f")
	big := make([]string, 2600)
	for i := range big {
		big[i] = strconv.Itoa(9_000_000_000 + i)
	}
	if out := e.must(orderCall(k, id, big...), http.StatusBadRequest); out["error"].(map[string]any)["field"] != "body" {
		t.Fatalf("over 32KB: %v, want field body", out)
	}
	e.must(orderCall(k, id, big[:2500]...), http.StatusConflict) // it fits, and is out of date
}

// Two KOLs order the videos of neighbouring folders, and a third puts the first videos into two new ones, while the
// transcoder goes on with all of them. Locked through the index on (post_id, position), neighbours share the gap between them
// and would deadlock.
func TestRule_VideoOrderNoDeadlock(t *testing.T) {
	e := newEnv(t)
	var loops []func()
	for range 2 {
		k := e.newKol()
		id := e.kolFolder(k, "f")
		var videos []string
		for range 15 {
			videos = append(videos, e.addVideo(k, id, "v", post.VideoUploading))
		}
		order := slices.Clone(videos)
		loops = append(loops, func() {
			slices.Reverse(order)
			e.must(orderCall(k, id, order...), http.StatusNoContent)
		}, func() {
			for _, status := range []int{post.VideoProcessing, post.VideoUploading} {
				e.exec(`UPDATE videos SET status = ? WHERE id = ? AND status <> ?`, status, videos[rand.IntN(len(videos))], status)
			}
		})
	}
	k := e.newKol()
	loops = append(loops, func() {
		statuses, _ := e.atOnce(addCall(k, e.kolFolder(k, "f"), newKey()), addCall(k, e.kolFolder(k, "f"), newKey()))
		if !slices.Equal(statuses, []int{201, 201}) {
			t.Errorf("the first videos of two folders: %v", statuses)
		}
	})
	stop := meanwhile(loops...)
	time.Sleep(3 * time.Second)
	stop()
}

// The two writes that are about all videos of a post lock the post, its versions and its videos, each by primary key and
// without the gaps. MySQL also locks the end of a page before a row that begins the next one; ids only grow, so nobody waits
// for that.
func TestRule_VideoOrderLocksOnlyItsRows(t *testing.T) {
	e := newEnv(t)
	db, k := newFaultDB(t), e.newKol()
	online, _ := e.published(k, "v")
	e.edit(k, online, "x", 0, []any{})
	draft := e.kolFolder(k, "f")
	for range 4 { // MySQL scans, and locks, a table of up to four rows, whatever index it is told to use
		e.kolFolder(k, "f")
	}
	for range 10 { // the ids of the two folders take turns
		e.addVideo(k, online, "v", post.VideoFresh)
		e.addVideo(k, draft, "v", post.VideoFresh)
	}
	e.exec(`ANALYZE TABLE posts, versions, videos`)
	e.serve(db.DB)
	for _, id := range []string{online, draft} {
		videos := strings.Split(e.text(`SELECT GROUP_CONCAT(id ORDER BY id DESC) FROM videos WHERE post_id = ?`, id), ",")
		write := orderCall(k, id, videos...)
		if id == draft {
			write = kolCall(k, "DELETE", "/posts/"+id, nil)
		}
		want := []string{"posts " + id}
		for _, version := range strings.Split(e.text(`SELECT GROUP_CONCAT(id) FROM versions WHERE post_id = ?`, id), ",") {
			want = append(want, "versions "+version)
		}
		for _, video := range videos {
			want = append(want, "videos "+video)
		}
		var got []string
		db.setFault(func(query string, args []driver.NamedValue) (bool, error) {
			if commit(query, args) {
				locks, err := post.Each(context.Background(), testDB, `SELECT CONCAT(object_name, ' ', lock_data, IF(index_name = 'PRIMARY' AND lock_mode LIKE '%REC_NOT_GAP', '',
						CONCAT(' ', index_name, ' ', lock_mode))) FROM performance_schema.data_locks
					WHERE object_schema = DATABASE() AND lock_type = 'RECORD' AND NOT (index_name = 'PRIMARY' AND lock_data = 'supremum pseudo-record')`, nil,
					func(rows *sql.Rows, lock *string) error { return rows.Scan(lock) })
				if err != nil {
					t.Fatal(err)
				}
				for _, lock := range locks {
					got = append(got, *lock)
				}
			}
			return true, nil
		})
		e.must(write, http.StatusNoContent)
		slices.Sort(got)
		if slices.Sort(want); !slices.Equal(got, want) {
			t.Fatalf("%s %s locked\n%q\nwant\n%q", write.method, write.path, got, want)
		}
	}
}
