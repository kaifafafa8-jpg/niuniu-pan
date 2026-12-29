package main

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"maps"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/discover"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/drive"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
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

func orderCall(k kolAccount, id string, videos ...string) call {
	return kolCall(k, "PUT", "/posts/"+id+"/video-order", map[string]any{"video_ids": videos})
}

// stored is everything that the tables have of a post.
func (e *env) stored(q post.Queryer, id string) string {
	e.t.Helper()
	out := ""
	for _, query := range []string{`posts WHERE id = ?`, `versions WHERE post_id = ? ORDER BY id`, `videos WHERE post_id = ? ORDER BY id`,
		`verdicts WHERE post_id = ? ORDER BY id`, `user_saves WHERE post_id = ? ORDER BY user_id`} {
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
					out += " " + name + "=" + row[i].String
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

	made := kolCall(k, "POST", "/posts", map[string]any{"key": newKey(), "folder_name": "f", "text": "", "media_type": 1, "media_count": 2})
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
	added := kolCall(k, "POST", "/posts/"+id+"/videos", map[string]any{"key": newKey(), "title": "v", "size_bytes": 1})
	video := idOf(e.must(added, http.StatusCreated), "video")
	if out := e.must(added, http.StatusCreated); idOf(out, "video") != video || out["upload"] == nil {
		t.Fatalf("video %s added again: %v", video, out)
	}
	e.becomes(video, post.VideoFresh)
	e.send(k, id)
	if out := e.must(added, http.StatusCreated); idOf(out, "video") != video || out["upload"] != nil {
		t.Fatalf("video %s added again while it waits: %v", video, out)
	}
	e.kolDo(k, "POST", "/posts/"+id+"/videos", map[string]any{"key": newKey(), "title": "v", "size_bytes": 1}, http.StatusConflict)
	if n := e.rows(`SELECT id FROM videos WHERE post_id = ?`, id); n != 1 {
		t.Fatalf("%d videos", n)
	}

	e.cancel(k, id)
	for range 10 {
		for _, c := range []struct {
			what, path string
			body       map[string]any
		}{
			{"post", "/posts", map[string]any{"key": newKey(), "folder_name": "f", "text": "x", "media_type": 0, "media_count": 0}},
			{"video", "/posts/" + id + "/videos", map[string]any{"key": newKey(), "title": "v", "size_bytes": 1}},
		} {
			call := kolCall(k, "POST", c.path, c.body)
			statuses, out := e.atOnce(call, call, call)
			if !slices.Equal(statuses, []int{201, 201, 201}) || idOf(out[0], c.what) != idOf(out[1], c.what) || idOf(out[0], c.what) != idOf(out[2], c.what) {
				t.Fatalf("three times at once: %v %v", statuses, out)
			}
			if n := e.rows(`SELECT id FROM `+c.what+`s WHERE client_key = ?`, c.body["key"]); n != 1 {
				t.Fatalf("%d %ss", n, c.what)
			}
		}
	}
}

// Every write of the table, with the transcoder's, on the last posts of one KOL, which are neighbours in every index. None may
// be the victim of a deadlock: that would be a 500 for somebody, or a lost step of the transcoder.
func TestRule_NoDeadlock(t *testing.T) {
	e := newEnv(t)
	k, boss := e.newKol(), e.newStaff("admin")
	kol, fan, reviewer := e.parseUint(k.id), e.parseUint(e.createUser().id), e.parseUint(e.anyReviewer().id)
	before := e.text(`SELECT COALESCE(MAX(id), 0) FROM versions`)
	ctx, s, users, discovers, why := context.Background(), e.posts, &drive.Store{DB: testDB}, &discover.Store{DB: testDB}, "x"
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
			if rand.IntN(3) > 0 { // or the posts would not live long enough for the rest
				return httpx.ErrInvalidState
			}
			return errOf(s.Create(ctx, kol, newKey(), "f", post.Content{Text: "x"}))
		},
		"K2 save a text":  func(p *post.Post) error { return errOf(s.Save(ctx, kol, p.ID, p.W().ID, "x", 0, nil)) },
		"K2 save a film":  func(p *post.Post) error { return errOf(s.Save(ctx, kol, p.ID, p.W().ID, "", 2, []*int{nil})) },
		"K3 drop":         func(p *post.Post) error { return errOf(s.DropDraft(ctx, kol, p.ID)) },
		"K4 send":         func(p *post.Post) error { return errOf(s.Send(ctx, kol, p.ID, p.W().ID)) },
		"K5 cancel":       func(p *post.Post) error { return errOf(s.Cancel(ctx, kol, p.ID)) },
		"K6 delete":       func(p *post.Post) error { return s.Delete(ctx, kol, p.ID) },
		"K7 hide":         func(p *post.Post) error { return errOf(s.SetHidden(ctx, kol, p.ID, !p.Hidden)) },
		"K8 pin":          func(p *post.Post) error { return errOf(s.SetPinned(ctx, kol, p.ID, p.PinnedAt == 0)) },
		"K9 rename":       func(p *post.Post) error { return errOf(s.Rename(ctx, kol, p.ID, "g")) },
		"K10 add a video": func(p *post.Post) error { return errOf(s.AddVideo(ctx, kol, p.ID, newKey(), "v", 1)) },
		"K11 delete one":  func(p *post.Post) error { return s.DeleteVideo(ctx, kol, video(p)) },
		"K12 rename one":  func(p *post.Post) error { return errOf(s.RenameVideo(ctx, kol, video(p), "w")) },
		"K12 order": func(p *post.Post) error {
			var ids []uint64
			for _, v := range slices.Backward(p.Videos) {
				ids = append(ids, v.ID)
			}
			return s.SetVideoOrder(ctx, kol, p.ID, ids)
		},
		"R1 refuse":     func(p *post.Post) error { return judge(p, 0, map[uint64]string{video(p): why}) },
		"R1 pass":       func(p *post.Post) error { return judge(p, 3, nil) },
		"R2 grade":      func(p *post.Post) error { return s.Regrade(ctx, reviewer, p.ID, 2) },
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
		"U1 save":        func(p *post.Post) error { return users.Save(ctx, fan, p.ID, e.now) },
		"U2 open":        func(p *post.Post) error { return errOf(users.Open(ctx, fan, p.ID, nil, 20)) },
		"U2 open a page": func(p *post.Post) error { return discovers.MarkSeen(ctx, fan, kol) },
		"U3 follow":      func(p *post.Post) error { return discovers.Follow(ctx, fan, kol, e.now) },
	}
	transcoder := func() {
		for table, steps := range map[string][2]int{"videos": {post.VideoProcessing, post.VideoFresh}, "versions": {post.Processing, post.Complete}} {
			for from, to := range map[int]int{1: steps[0], steps[0]: steps[1]} {
				rows, err := post.Each(ctx, testDB, `SELECT id FROM `+table+` WHERE status = ?`, []any{from}, func(rows *sql.Rows, id *uint64) error { return rows.Scan(id) })
				for _, id := range rows {
					if err == nil {
						_, err = testDB.Exec(`UPDATE `+table+` SET status = ? WHERE id = ? AND status = ?`, to, *id, from)
					}
				}
				if err != nil {
					t.Errorf("the transcoder: %v", err)
				}
			}
		}
	}

	e.kolFolder(k, "f")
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
				posts, err := post.Load(ctx, testDB, `p.kol_id = ? ORDER BY p.id DESC LIMIT 3`, kol)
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
	if n := e.rows(`SELECT id FROM posts p WHERE kol_id = ? AND (SELECT COUNT(*) FROM versions WHERE id IN (p.live_id, p.draft_id)) <> (live_id IS NOT NULL) + (draft_id IS NOT NULL)`, kol); n > 0 {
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
		"K10 add a video": {draft, func(id string) call {
			return kolCall(k, "POST", "/posts/"+id+"/videos", map[string]any{"key": newKey(), "title": "w", "size_bytes": 1})
		}, isSent, http.StatusConflict},
		"K11 delete a video": {draft, func(id string) call { return kolCall(k, "DELETE", "/videos/"+video(id), nil) }, isSent, http.StatusConflict},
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
