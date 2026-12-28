package main

import (
	"database/sql/driver"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
)

// Contract "提交审核": nothing is judged that its KOL has not sent in, and what that is does not change until the verdict.

// listed is one of a KOL's five lists, as the ids of the folders.
func (e *env) listed(k kolAccount, list string) string {
	e.t.Helper()
	return ids(e.list(k.token, "/api/v1/kol/posts?list="+list), "id")
}

// trySend is send where another answer than yes is expected.
func (e *env) trySend(k kolAccount, folderID string, from any, want int) {
	e.t.Helper()
	e.kolDo(k, "PUT", "/posts/"+folderID+"/sent", map[string]any{"sent": true, "from": from}, want)
}

func (e *env) tryCancel(k kolAccount, folderID string, want int) {
	e.t.Helper()
	e.kolDo(k, "PUT", "/posts/"+folderID+"/sent", map[string]any{"sent": false}, want)
}

func (e *env) deleteVideo(k kolAccount, id string, want int) {
	e.t.Helper()
	e.kolDo(k, "DELETE", "/videos/"+id, nil, want)
}

// becomes gives a video another status, as the transcoder does.
func (e *env) becomes(video string, status int) {
	e.t.Helper()
	e.exec(`UPDATE videos SET status = ? WHERE id = ?`, status, video)
}

// sentAt is what the database says, whether or not the folder still waits.
func (e *env) sentAt(folderID string) string {
	e.t.Helper()
	return e.text(`SELECT COALESCE(DATE_FORMAT(sent_at, '%Y-%m-%dT%TZ'), '') FROM folders WHERE id = ?`, folderID)
}

// AC110: folders come and go with their posts, and the figures are for admins.
func TestAC110_RemovedRoutes(t *testing.T) {
	e := newEnv(t)
	k, boss := e.newKol(), e.newStaff("admin")
	f := e.kolFolder(k, "f")
	for _, c := range [][2]string{{"GET", "/stats?by=day"}, {"GET", "/folders"}, {"POST", "/folders"}, {"DELETE", "/folders/" + f}} {
		st, out := e.do(call{method: c[0], path: "/api/v1/kol" + c[1], token: k.token, body: map[string]string{"name": "x"}})
		expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	}
	if got := e.listed(k, "draft"); got != f {
		t.Fatalf("posts %s, want %s", got, f)
	}
	e.staffDo("admin", boss, "GET", "/kols/"+k.id+"/stats?by=day", nil, http.StatusOK)
}

// AC111: neither its last file nor a save nor the end of a transcoding sends a post in. The KOL does.
func TestAC111_DraftNeverQueued(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, png := samples(t)
	k, u := we.newKol(), we.createUser()
	post, tokens := we.kolPost(k, "f", "", 1, 1)
	f := post["id"].(string)
	live := we.livePost(k, 1, 1)
	seen := func() string {
		_, out := we.do(call{host: findHost, method: "GET", path: "/api/v1/feed?kol_id=" + k.id})
		return fmt.Sprint(out["items"])
	}
	before := seen()
	expect := func(when string) {
		t.Helper()
		if we.listed(k, "draft") != f || we.listed(k, "published") != live || we.listed(k, "waiting") != "" || we.queue(k) != "" || seen() != before {
			t.Fatalf("%s: draft %s, published %s, queue %q, users see %s", when, we.listed(k, "draft"), we.listed(k, "published"), we.queue(k), seen())
		}
		st, out := we.save(u.token, f)
		expectErr(t, st, out, http.StatusConflict, "NOT_SAVABLE")
		st, out = we.do(call{method: "GET", path: "/api/v1/folders/" + f, token: u.token})
		expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	}
	expect("made")
	we.uploadAll(tokens, png, "")
	expect("complete")
	_, tokens = we.edit(k, live, "", 1, 2, 0)
	expect("a draft of an online post")
	we.uploadAll(tokens, png, "")
	expect("that complete")
	for _, folder := range []string{f, live} {
		video, up := we.kolVideo(k, folder, int64(len(mp4)))
		expect("a video to come")
		if w := we.upload(up["token"].(string), mp4); w.Code != http.StatusNoContent {
			t.Fatalf("upload = %d %s", w.Code, w.Body)
		}
		expect("a video uploaded")
		we.w.Process(t.Context(), we.parseUint(video))
		expect("a video transcoded")
	}
	we.edit(k, f, "words", 1, 1, 0)
	we.edit(k, live, "words", 1, 2, 0, 1)
	expect("saved once more")
	we.send(k, f)
	we.send(k, live)
	if got := we.queue(k); got != f+":new "+live+":edit" {
		t.Fatalf("queue %q", got)
	}
}

// AC112: every post is in one of the five lists, and what moves it there is a click or a verdict.
func TestAC112_FiveLists(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	names := []string{"draft", "waiting", "rejected", "published", "hidden"}
	next := func() { e.now = e.now.Add(time.Minute) }
	expect := func(when string, want map[string][]string) {
		t.Helper()
		counts := e.kolDo(k, "GET", "/posts/counts", nil, http.StatusOK)
		for _, name := range names {
			if got := e.listed(k, name); got != strings.Join(want[name], ",") || counts[name] != float64(len(want[name])) {
				t.Fatalf("%s: %s holds %s, counted %v, want %v", when, name, got, counts[name], want[name])
			}
			var paged []string
			for cursor := ""; len(paged) < len(want[name]); {
				page := e.kolDo(k, "GET", "/posts?limit=1&list="+name+cursor, nil, http.StatusOK)
				paged = append(paged, rowIDs(page)...)
				if len(paged) == len(want[name]) != (page["next_cursor"] == nil) {
					t.Fatalf("%s: %s after %v: next %v", when, name, paged, page["next_cursor"])
				}
				cursor = fmt.Sprint("&cursor=", page["next_cursor"])
			}
			if !slices.Equal(paged, want[name]) {
				t.Fatalf("%s: %s page by page %v, want %v", when, name, paged, want[name])
			}
			for _, folder := range want[name] {
				if p := e.post(k, folder); p["list"] != name {
					t.Fatalf("%s: %v is in %s", when, p, name)
				}
			}
		}
	}
	// Drafts by when they were saved last, the waiting by when they were sent in, all others by their publish time.
	d1, d2 := e.kolFolder(k, "f"), e.kolFolder(k, "f") // in the same second
	w1, r, p1, p2, h := e.kolFolder(k, "f"), e.kolFolder(k, "f"), e.kolFolder(k, "f"), e.kolFolder(k, "f"), e.kolFolder(k, "f")
	for _, folder := range []string{w1, r, p1, p2, h} {
		e.addVideo(folder, "v", 5)
	}
	next()
	w2, _ := e.sent(k, "f")
	next()
	for _, folder := range []string{w1, r, h, p2} {
		e.send(k, folder)
	}
	next()
	e.send(k, p1)
	next()
	e.judge(r, 0)
	for _, folder := range []string{h, p1, p2} {
		e.judge(folder, 3)
	}
	e.hide(k, h, true)
	e.pin(k, p2, true)
	want := map[string][]string{"draft": {d2, d1}, "waiting": {w1, w2}, "rejected": {r}, "published": {p1, p2}, "hidden": {h}}
	expect("made", want)
	next()
	e.edit(k, d1, "x", 0, 0)
	want["draft"] = []string{d1, d2}
	expect("a draft saved", want)
	e.exec(`UPDATE posts SET status = 8 WHERE folder_id = ?`, p1)
	expect("stopped with its KOL", want)
	e.exec(`UPDATE posts SET status = 5 WHERE folder_id = ?`, p1)
	alerts := func() string {
		t.Helper()
		counts := e.kolDo(k, "GET", "/posts/counts", nil, http.StatusOK)
		var out []string
		for _, name := range names {
			if counts[name+"_alert"] == true {
				out = append(out, name)
			}
		}
		if _, there := counts["rejected_alert"]; there || len(counts) != 9 {
			t.Fatalf("counts %v", counts)
		}
		return strings.Join(out, " ")
	}
	if got := alerts(); got != "" {
		t.Fatalf("alerts for %s", got)
	}

	// Nothing that the KOL saves, uploads or deletes moves a post, nor does sending in what is online.
	for _, folder := range []string{d1, r, p1, h} {
		e.edit(k, folder, "y", 0, 0)
		e.deleteVideo(k, e.addVideo(folder, "v", 5), http.StatusNoContent)
		video, _ := e.kolVideo(k, folder, 1)
		expect("saved, a video uploading", want)
		e.becomes(video, 5)
		expect("transcoded", want)
		if folder == p1 || folder == h {
			e.send(k, folder)
			expect("sent in", want)
			e.judge(folder, 0)
			expect("turned down", want)
		}
	}
	// The dot on a tab: something came to nothing, and no list has told the KOL so. What waits needs nothing from him.
	if got := alerts(); got != "published hidden" {
		t.Fatalf("edits turned down: alerts for %q", got)
	}
	e.send(k, p1)
	e.kolDo(k, "DELETE", "/posts/"+h+"/draft", nil, http.StatusOK)
	if got := alerts(); got != "" {
		t.Fatalf("one sent in again, one given up: alerts for %q", got)
	}
	e.cancel(k, p1)
	e.kolDo(k, "DELETE", "/posts/"+p1+"/draft", nil, http.StatusOK)
	for _, c := range []struct {
		folder string
		status int
		want   string
	}{{d2, 4, "draft"}, {w1, 4, "waiting"}, {p2, 6, "published"}, {h, 4, "hidden"}, {r, 4, ""}, {r, 6, ""}} {
		video := e.addVideo(c.folder, "v", c.status)
		if got := alerts(); got != c.want {
			t.Fatalf("a video in status %d: alerts for %q, want %q", c.status, got, c.want)
		}
		e.deleteVideo(k, video, http.StatusNoContent)
	}
	e.edit(k, h, "", 1, 1)
	if got := alerts(); got != "" {
		t.Fatalf("a picture still to come: alerts for %q", got)
	}
	e.exec(`UPDATE posts SET status = 3 WHERE edit_of = ?`, e.postOf(h))
	if got := alerts(); got != "hidden" {
		t.Fatalf("it came to nothing: alerts for %q", got)
	}

	// Verdicts, clicks and takedowns do move it.
	e.now = e.now.Add(time.Minute)
	e.send(k, d1)
	want["draft"], want["waiting"] = []string{d2}, []string{d1, w1, w2}
	expect("sent in", want)
	e.cancel(k, d1)
	want["draft"], want["waiting"] = []string{d1, d2}, []string{w1, w2}
	expect("called back", want)
	e.change(p1, 0)
	want["published"], want["rejected"] = []string{p2}, []string{p1, r}
	if e.post(k, p1)["saved_at"].(string) < e.post(k, r)["saved_at"].(string) {
		slices.Reverse(want["rejected"])
	}
	expect("taken down", want)
	e.send(k, p1)
	want["rejected"], want["waiting"] = []string{r}, []string{p1, w1, w2}
	expect("and sent in", want)
	if p := e.post(k, p1); p["status"] != 7.0 || p["reason"] != "画质差" {
		t.Fatalf("taken down and waiting: %v", p)
	}
	e.change(p1, 3)
	want["published"], want["waiting"] = []string{p1, p2}, []string{w1, w2}
	expect("put back", want)
	e.again(r, http.StatusConflict) // its KOL has saved since
	e.exec(`UPDATE videos SET status = 4 WHERE folder_id = ?`, w1)
	e.exec(`UPDATE posts SET status = 3 WHERE folder_id = ?`, w2)
	want["waiting"], want["draft"] = nil, []string{d1, w2, w1, d2}
	expect("nothing left to judge", want)

	for _, query := range []string{"", "?list=", "?list=all"} {
		if out := e.kolDo(k, "GET", "/posts"+query, nil, http.StatusBadRequest); out["error"].(map[string]any)["field"] != "list" {
			t.Fatalf("%q: %v", query, out)
		}
	}
}

// AC113: what can be sent in, and what the KOL is told when it cannot.
func TestAC113_WhatCanBeSentIn(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	for _, c := range []struct {
		post, draft int   // statuses, 0: no draft
		videos      []int // statuses
		todo        any
	}{
		{4, 0, []int{}, "no_video"}, {4, 0, []int{1}, "video_uploading"}, {4, 0, []int{5, 1}, "video_uploading"}, {4, 0, []int{2}, nil}, {4, 0, []int{5}, nil},
		{4, 0, []int{4}, "no_video"}, {4, 0, []int{6}, "no_video"}, {4, 0, []int{4, 5}, nil}, {4, 0, []int{4, 6, 2}, nil},
		{1, 0, []int{5}, "media"}, {3, 0, []int{5}, "media"}, {1, 0, []int{1}, "media"}, {2, 0, []int{}, "no_video"}, {2, 0, []int{5}, nil},
		{7, 0, []int{5}, nil}, {7, 0, []int{6}, "no_video"}, {7, 4, []int{5}, nil}, {7, 1, []int{5}, "media"}, {7, 3, []int{5}, "media"}, {7, 4, []int{}, "no_video"},
		{5, 0, []int{}, "nothing"}, {5, 0, []int{3}, "nothing"}, {5, 0, []int{3, 4, 6}, "nothing"}, {5, 0, []int{3, 5}, nil}, {5, 0, []int{2}, nil}, {5, 0, []int{3, 1}, "video_uploading"},
		{5, 4, []int{}, nil}, {5, 4, []int{4}, nil}, {5, 4, []int{3, 1}, "video_uploading"}, {5, 1, []int{5}, "media"}, {5, 3, []int{5}, "media"}, {5, 2, []int{}, nil}, {5, 7, []int{}, nil},
		{6, 0, []int{3}, "nothing"}, {6, 0, []int{5}, nil}, {6, 4, []int{}, nil},
	} {
		f := e.kolFolder(k, "f")
		if c.post > 4 {
			f = e.published(k)
		}
		if c.draft > 0 {
			e.edit(k, f, "x", 0, 0)
			e.exec(`UPDATE posts SET status = ? WHERE edit_of = ?`, c.draft, e.postOf(f))
		}
		e.exec(`UPDATE posts SET status = ? WHERE folder_id = ?`, c.post, f)
		for _, status := range c.videos {
			e.addVideo(f, "v", status)
		}
		p := e.post(k, f)
		if p["todo"] != c.todo {
			t.Errorf("%+v: %v", c, p["todo"])
		}
		e.trySend(k, f, "1", http.StatusConflict) // not what the KOL has before him
		if c.todo != nil {
			e.trySend(k, f, p["version"], http.StatusConflict)
			if e.sentAt(f) != "" {
				t.Errorf("%+v: refused, and sent in", c)
			}
			continue
		}
		at := e.now
		for range 2 { // the second click changes nothing
			e.trySend(k, f, p["version"], http.StatusOK)
			if p := e.post(k, f); p["sent_at"] != rfc(at) || p["todo"] != nil {
				t.Errorf("%+v: sent in at %v, todo %v", c, p["sent_at"], p["todo"])
			}
			e.now = e.now.Add(time.Second)
		}
	}
	f := e.kolFolder(k, "f")
	if out := e.kolDo(k, "PUT", "/posts/"+f+"/sent", map[string]any{"from": "1"}, http.StatusBadRequest); out["error"].(map[string]any)["field"] != "sent" {
		t.Fatalf("%v", out)
	}
	e.tryCancel(k, f, http.StatusConflict)
}

// AC114: what waits for a verdict does not change; all else goes on.
func TestAC114_FrozenWhileWaiting(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	for _, online := range []bool{false, true} {
		f := e.kolFolder(k, "f")
		if online {
			f = e.published(k)
			e.edit(k, f, "draft", 0, 0)
		}
		fresh := e.addPlayableVideo(f, 1)
		e.exec(`UPDATE videos SET status = 5, ready_at = NULL, published_at = NULL WHERE id = ?`, fresh)
		transcoding, failed, refused, live := e.addVideo(f, "v", 2), e.addVideo(f, "v", 4), e.addVideo(f, "v", 6), ""
		all := []string{fresh, transcoding, failed, refused}
		if online {
			live = e.addVideo(f, "v", 3)
			all = append(all, live)
		}
		e.send(k, f)
		version := e.post(k, f)["version"].(string)
		for range 2 { // still being transcoded, and before a reviewer
			waits := func() string {
				return e.text(`SELECT CONCAT_WS('/', sent_at, (SELECT GROUP_CONCAT(id, ':', status, ':', text) FROM posts WHERE f.id IN (folder_id, (SELECT folder_id FROM posts p WHERE p.id = posts.edit_of))),
					(SELECT GROUP_CONCAT(id, ':', status ORDER BY id) FROM videos WHERE folder_id = f.id AND status IN (2, 5))) FROM folders f WHERE id = ?`, f)
			}
			before := waits()
			if st, out := e.tryEdit(k, f, version, "x", 0, []any{}); st != http.StatusConflict {
				t.Fatalf("save = %d %v", st, out)
			}
			e.kolDo(k, "DELETE", "/posts/"+f+"/draft", nil, http.StatusConflict)
			e.kolDo(k, "DELETE", "/posts/"+f, nil, http.StatusConflict)
			e.kolDo(k, "POST", "/folders/"+f+"/videos", map[string]any{"title": "v", "size_bytes": 1}, http.StatusConflict)
			e.deleteVideo(k, fresh, http.StatusConflict)
			e.deleteVideo(k, transcoding, http.StatusConflict)

			e.kolDo(k, "PATCH", "/folders/"+f, map[string]string{"name": "g"}, http.StatusOK)
			e.kolDo(k, "PATCH", "/videos/"+fresh, map[string]string{"title": "w"}, http.StatusOK)
			e.kolDo(k, "POST", "/videos/"+fresh+"/cover-upload", nil, http.StatusOK)
			slices.Reverse(all)
			e.kolDo(k, "PUT", "/folders/"+f+"/video-order", map[string]any{"video_ids": all}, http.StatusNoContent)
			e.pin(k, f, true)
			if online {
				e.hide(k, f, true)
				e.hide(k, f, false)
			}
			if w := e.raw(call{method: "GET", path: "/api/v1/kol/hls/" + fresh + ".m3u8", token: k.token}); w.Code != http.StatusOK {
				t.Fatalf("play = %d %s", w.Code, w.Body)
			}
			if after := waits(); after != before {
				t.Fatalf("online %v: %s became %s", online, before, after)
			}
			e.becomes(transcoding, 5)
		}
		item := e.item(f)["version"]
		for _, id := range []string{failed, refused, live} {
			if id != "" {
				e.deleteVideo(k, id, http.StatusNoContent)
			}
			if got := e.item(f)["version"]; (got == item) != (id == failed) && id != "" { // reviewers have not seen the failed one
				t.Fatalf("video %s deleted: the version was %v and is %v", id, item, got)
			}
			item = e.item(f)["version"]
		}
		if p := e.post(k, f); p["sent_at"] == nil || e.queue(k) == "" {
			t.Fatalf("it does not wait any more: %v", p)
		}
		e.judge(f, 3)
	}
}

// AC115: a KOL can take back what he has sent in, until the verdict, and finds all as it was.
func TestAC115_CancelGoesBack(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	draft := e.kolFolder(k, "f")
	refused, _ := e.sent(k, "f")
	e.judge(refused, 0)
	online := e.published(k)
	e.edit(k, online, "x", 0, 0)
	e.send(k, online)
	e.judge(online, 0)
	e.addVideo(draft, "v", 5)
	for _, f := range []string{draft, refused, online} {
		before := fmt.Sprint(e.post(k, f))
		for range 2 {
			p := e.send(k, f)
			if want := map[bool]string{true: "published", false: "waiting"}[f == online]; p["list"] != want || p["sent_at"] == nil || e.queue(k) == "" {
				t.Fatalf("sent in: %v", p)
			}
			if got := e.cancel(k, f); fmt.Sprint(got) != before || fmt.Sprint(e.post(k, f)) != before || e.queue(k) != "" {
				t.Fatalf("called back: %v, before %s", got, before)
			}
			e.tryCancel(k, f, http.StatusConflict)
		}
		e.send(k, f)
		e.judge(f, 3)
		e.tryCancel(k, f, http.StatusConflict)
	}
}

// AC116: what is done to an online post is seen by nobody until it passes, and moves it to no other list.
func TestAC116_OnlinePostStaysAsItIs(t *testing.T) {
	e := newEnv(t)
	u := e.createUser()
	for _, list := range []string{"published", "hidden"} {
		k := e.newKol()
		f, old := e.sent(k, "f")
		e.judge(f, 3)
		e.save(u.token, f)
		if list == "hidden" {
			e.hide(k, f, true)
		}
		sees := func() string {
			_, out := e.do(call{host: findHost, method: "GET", path: "/api/v1/feed?kol_id=" + k.id})
			return fmt.Sprint(out["items"], ids(e.list(u.token, "/api/v1/saves/"+f+"/videos"), "id"))
		}
		before := sees()
		expect := func(when string) map[string]any {
			t.Helper()
			p := e.post(k, f)
			if p["list"] != list || p["text"] != "text" || sees() != before {
				t.Fatalf("%s: %v, users see %s, before %s", when, p, sees(), before)
			}
			return p
		}
		e.edit(k, f, "new", 0, 0)
		fresh, bad := e.addVideo(f, "fresh", 5), e.addVideo(f, "bad", 5)
		expect("saved")
		e.now = e.now.Add(time.Minute)
		e.send(k, f)
		if p := expect("sent in"); p["sent_at"] != rfc(e.now) || e.listed(k, "waiting") != "" {
			t.Fatalf("%v", p)
		}
		e.desk("PUT", "/queue/"+f, e.verdict(f, 0, map[string]any{bad: "黑屏"}), http.StatusNoContent)
		if p := expect("turned down"); p["draft"].(map[string]any)["reason"] != "画质差" || p["reason"] != nil || e.videoRow(fresh) != "5" || e.videoRow(bad) != "6黑屏" {
			t.Fatalf("%v, videos %s and %s", p, e.videoRow(fresh), e.videoRow(bad))
		}
		// Changed in one place it passes; nothing is uploaded again. A hidden post comes out with it.
		e.edit(k, f, "better", 0, 0)
		e.send(k, f)
		e.judge(f, 3)
		if p := e.post(k, f); p["list"] != "published" || p["text"] != "better" || p["draft"] != nil || e.videoRow(fresh) != "3" || e.videoRow(bad) != "6黑屏" {
			t.Fatalf("passed: %v, videos %s and %s", p, e.videoRow(fresh), e.videoRow(bad))
		}
		// But not with nothing but videos. Those that do not pass are turned down, each with a reason.
		e.hide(k, f, list == "hidden")
		one, two := e.addVideo(f, "one", 5), e.addVideo(f, "two", 5)
		e.send(k, f)
		e.desk("PUT", "/queue/"+f, e.verdict(f, 0, map[string]any{two: "黑屏"}), http.StatusNoContent)
		if p := e.post(k, f); p["list"] != list || p["reason"] != nil || p["draft"] != nil || e.videoRow(one) != "6画质差" || e.videoRow(two) != "6黑屏" {
			t.Fatalf("videos turned down: %v, %s and %s", p, e.videoRow(one), e.videoRow(two))
		}
		three := e.addVideo(f, "three", 5)
		e.send(k, f)
		e.judge(f, 3)
		if p := e.post(k, f); p["list"] != list || e.videoRow(three) != "3" || len(e.list(u.token, "/api/v1/saves/"+f+"/videos")) != 3 {
			t.Fatalf("a video passed: %v, %s, beside %s", p, e.videoRow(three), old)
		}
	}
}

// AC120: after a no the post stays where the KOL finds the reason, until he sends it in again with whatever he has changed.
func TestAC120_RefusedStaysPut(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	f, v := e.sent(k, "f")
	e.judge(f, 0)
	expect := func(when string) {
		t.Helper()
		if p := e.post(k, f); p["list"] != "rejected" || p["reason"] != "画质差" || p["was_live"] != false {
			t.Fatalf("%s: %v", when, p)
		}
	}
	expect("turned down")
	e.edit(k, f, "better", 0, 0)
	expect("saved")
	other := e.addVideo(f, "other", 5)
	expect("a video added")
	e.deleteVideo(k, v, http.StatusNoContent)
	expect("one deleted")
	e.send(k, f)
	e.desk("PUT", "/queue/"+f, e.verdict(f, 0, map[string]any{other: "黑屏"}), http.StatusNoContent)
	expect("turned down again")
	if p := e.post(k, f); p["text"] != "better" || p["draft"] != nil || p["todo"] != "no_video" {
		t.Fatalf("the only video was turned down by itself: %v", p)
	}
	e.trySend(k, f, e.post(k, f)["version"], http.StatusConflict)
	e.deleteVideo(k, other, http.StatusNoContent)
	e.addVideo(f, "third", 5)
	e.send(k, f)
	if got := e.queue(k); got != f+":again" {
		t.Fatalf("queue %q", got)
	}
	e.judge(f, 3)
}

// AC121: the end of a takedown lets out what it took away, never what a reviewer has turned down or nobody has judged.
func TestAC121_RestoreNeverShowsRefused(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser()
	f, live := e.sent(k, "f")
	e.judge(f, 3)
	e.save(u.token, f)
	e.edit(k, f, "x", 0, 0)
	turnedDown := e.addVideo(f, "turned down with the edit", 5)
	e.send(k, f)
	e.judge(f, 0)
	e.change(f, 0)
	if p := e.post(k, f); p["list"] != "rejected" || p["reason"] != "画质差" || p["draft"].(map[string]any)["reason"] != "画质差" {
		t.Fatalf("taken down: %v", p)
	}
	unseen := e.addVideo(f, "unseen", 5)
	e.change(f, 3)
	if got := ids(e.list(u.token, "/api/v1/saves/"+f+"/videos"), "id"); got != live || e.videoRow(turnedDown) != "5" || e.videoRow(unseen) != "5" {
		t.Fatalf("a saver sees %s, want %s; the others are %s and %s", got, live, e.videoRow(turnedDown), e.videoRow(unseen))
	}
	if got := e.queue(k); got != "" {
		t.Fatalf("queue %q", got)
	}
	// Waiting with nothing but videos it can come back, and they go on waiting.
	e.kolDo(k, "DELETE", "/posts/"+f+"/draft", nil, http.StatusOK)
	e.send(k, f)
	e.change(f, 0)
	if p := e.post(k, f); p["list"] != "waiting" || p["reason"] != "画质差" || e.queue(k) != f+":again" {
		t.Fatalf("taken down while it waits: %v, queue %q", p, e.queue(k))
	}
	e.change(f, 3)
	if p := e.post(k, f); p["list"] != "published" || p["sent_at"] == nil || e.queue(k) != f+":videos" {
		t.Fatalf("back: %v, queue %q", p, e.queue(k))
	}
}

// AC122: a verdict that was wrong can be given anew while the folder is what the reviewer had before him.
func TestAC122_AgainNeedsUntouched(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	for _, c := range []struct {
		name string
		do   func(f, v string)
		want int
	}{
		{"nothing", func(_, _ string) {}, 204},
		{"a failed video", func(f, _ string) { e.addVideo(f, "v", 4) }, 204},
		{"a video renamed", func(_, v string) { e.kolDo(k, "PATCH", "/videos/"+v, map[string]string{"title": "x"}, http.StatusOK) }, 204},
		{"a draft saved", func(f, _ string) { e.edit(k, f, "x", 0, 0) }, 409},
		{"a video deleted", func(_, v string) { e.deleteVideo(k, v, http.StatusNoContent) }, 409},
		{"a video uploading", func(f, _ string) { e.addVideo(f, "v", 1) }, 409},
		{"a video being transcoded", func(f, _ string) { e.addVideo(f, "v", 2) }, 409},
		{"a video added", func(f, _ string) { e.addVideo(f, "v", 5) }, 409},
		{"one being replaced", func(f, v string) { e.deleteVideo(k, v, http.StatusNoContent); e.addVideo(f, "v", 1) }, 409},
		{"one replaced", func(f, v string) { e.deleteVideo(k, v, http.StatusNoContent); e.addVideo(f, "v", 5) }, 409},
	} {
		for _, wasLive := range []bool{false, true} {
			f := e.kolFolder(k, "f")
			v := e.addVideo(f, "v", 5)
			e.addVideo(f, "another", 5) // which is enough to have something to judge
			e.addVideo(f, "w", 6)
			e.send(k, f)
			sent := e.now
			if wasLive {
				e.judge(f, 3)
				e.change(f, 0)
			} else {
				e.judge(f, 0)
			}
			e.now = e.now.Add(time.Minute)
			c.do(f, v)
			if e.item(f)["again"] != (c.want == 204) {
				t.Errorf("%s: offered %v", c.name, e.item(f)["again"])
			}
			e.again(f, c.want)
			if c.want == 409 {
				if e.sentAt(f) != "" {
					t.Errorf("%s: refused, and it waits", c.name)
				}
				continue
			}
			// At its old place, and the KOL can take it back.
			if p := e.post(k, f); p["list"] != "waiting" || p["sent_at"] != rfc(sent) || p["reason"] != "画质差" || !strings.Contains(e.queue(k), f+":again") {
				t.Errorf("%s: %v, queue %q", c.name, p, e.queue(k))
			}
			e.again(f, http.StatusConflict)
			e.cancel(k, f)
			e.again(f, http.StatusNoContent)
			e.judge(f, 3)
		}
	}
	// Nothing to judge: all its videos were turned down one by one, at first or after a takedown, or there was none to see.
	f, v := e.sent(k, "f")
	e.desk("PUT", "/queue/"+f, e.verdict(f, 0, map[string]any{v: "黑屏"}), http.StatusNoContent)
	g, w := e.sent(k, "f")
	e.judge(g, 3)
	e.change(g, 0)
	e.send(k, g)
	e.desk("PUT", "/queue/"+g, e.verdict(g, 0, map[string]any{w: "黑屏"}), http.StatusNoContent)
	empty := e.published(k)
	e.change(empty, 0)
	// Nor is there a post that was turned down: only its new videos were, or nobody has judged it.
	videos := e.published(k)
	e.addVideo(videos, "v", 5)
	e.send(k, videos)
	e.judge(videos, 0)
	draft := e.kolFolder(k, "f")
	e.addVideo(draft, "v", 5)
	for _, folder := range []string{f, g, empty, videos, draft} {
		if e.item(folder)["again"] != false {
			t.Errorf("folder %s is offered", folder)
		}
		e.again(folder, http.StatusConflict)
	}
}

// AC124: a KOL does not wait for our transcoding: he sends it in, and the reviewers get it when all of it is done.
func TestAC124_SentWhileTranscoding(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	f := e.kolFolder(k, "f")
	first, second := e.addVideo(f, "v", 2), e.addVideo(f, "v", 2)
	e.exec(`UPDATE posts SET status = 2, media_type = 2, media_count = 1 WHERE folder_id = ?`, f)
	e.send(k, f)
	sent := rfc(e.now)
	for _, done := range []func(){
		func() {},
		func() { e.becomes(first, 5) },
		func() { e.becomes(second, 4) },
	} {
		done()
		e.now = e.now.Add(time.Hour)
		if p := e.post(k, f); p["list"] != "waiting" || p["sent_at"] != sent {
			t.Fatalf("the KOL sees %v", p)
		}
		if got := e.queue(k); got != "" {
			t.Fatalf("queue %q", got)
		}
		e.desk("GET", "/queue/"+f, nil, http.StatusNotFound)
		e.desk("PUT", "/queue/"+f, e.verdict(f, 3, nil), http.StatusConflict)
	}
	e.exec(`UPDATE posts SET status = 4 WHERE folder_id = ?`, f)
	it := e.item(f)
	if e.queue(k) != f+":new" || it["waiting_since"] != sent || it["publish_at"] != sent || len(it["videos"].([]any)) != 1 {
		t.Fatalf("queue %q, the desk sees %v", e.queue(k), it)
	}
	e.judge(f, 3)
	if p := e.post(k, f); p["published_at"] != sent || e.videoRow(first) != "3" || e.videoRow(second) != "4" {
		t.Fatalf("passed: %v, videos %s and %s", p, e.videoRow(first), e.videoRow(second))
	}
}

// AC125: a video that cannot be transcoded keeps nothing back. Reviewers do not see it, and its KOL does.
func TestAC125_FailedVideoNeverBlocks(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	names := func(f string) string {
		var out []string
		for _, v := range e.item(f)["videos"].([]any) {
			out = append(out, v.(map[string]any)["title"].(string))
		}
		return strings.Join(out, " ")
	}
	for _, online := range []bool{false, true} {
		f := e.kolFolder(k, "f")
		if online {
			f = e.published(k)
			e.edit(k, f, "x", 0, 0)
		}
		before := e.addVideo(f, "failed before", 4)
		good, late := e.addVideo(f, "good", 5), e.addVideo(f, "late", 2)
		p := e.send(k, f)
		if p["videos"].(map[string]any)["failed"] != 1.0 {
			t.Fatalf("%v", p)
		}
		e.becomes(late, 4)
		kind := map[bool]string{false: ":new", true: ":edit"}[online]
		if p := e.post(k, f); p["sent_at"] == nil || e.queue(k) != f+kind || names(f) != "good" {
			t.Fatalf("the KOL sees %v, queue %q, the desk sees %s", p, e.queue(k), names(f))
		}
		body := e.verdict(f, 3, nil)
		e.deleteVideo(k, before, http.StatusNoContent)
		e.desk("PUT", "/queue/"+f, body, http.StatusNoContent)
		if p := e.post(k, f); p["list"] != "published" || e.videoRow(good) != "3" || e.videoRow(late) != "4" || p["videos"].(map[string]any)["failed"] != 1.0 {
			t.Fatalf("passed: %v, videos %s and %s", p, e.videoRow(good), e.videoRow(late))
		}
		if counts := e.kolDo(k, "GET", "/posts/counts", nil, http.StatusOK); counts["published_alert"] != true {
			t.Fatalf("counts %v", counts)
		}
		if got := e.text(`SELECT videos FROM verdicts WHERE folder_id = ? ORDER BY id DESC LIMIT 1`, f); strings.Contains(got, "late") || strings.Contains(got, "before") {
			t.Fatalf("the record names %s", got)
		}
		e.deleteVideo(k, late, http.StatusNoContent)
	}
}

// Concurrency rule 2: when nothing that was sent in can be judged any more, the folder waits for nobody, wherever one looks.
func TestRule_NothingLeftReturns(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	for _, c := range []struct {
		name, list, todo string
		make             func() string
		fail             func(f string)
	}{
		{"the only video of a new post", "draft", "no_video", func() string { f := e.kolFolder(k, "f"); e.addVideo(f, "v", 2); return f }, nil},
		{"the only video of one turned down", "rejected", "no_video", func() string {
			f, v := e.sent(k, "f")
			e.judge(f, 0)
			e.deleteVideo(k, v, http.StatusNoContent)
			e.addVideo(f, "v", 2)
			return f
		}, nil},
		{"the only new video of an online post", "published", "nothing", func() string { f := e.published(k); e.addVideo(f, "v", 2); return f }, nil},
		{"the post's own", "draft", "media", func() string {
			f := e.kolFolder(k, "f")
			e.addVideo(f, "v", 5)
			e.exec(`UPDATE posts SET status = 2 WHERE folder_id = ?`, f)
			return f
		}, func(f string) { e.exec(`UPDATE posts SET status = 3 WHERE folder_id = ?`, f) }},
	} {
		f := c.make()
		e.send(k, f)
		if c.fail == nil {
			e.exec(`UPDATE videos SET status = 4 WHERE folder_id = ? AND status = 2`, f)
		} else {
			c.fail(f)
		}
		p := e.post(k, f)
		counts := e.kolDo(k, "GET", "/posts/counts", nil, http.StatusOK)
		if p["list"] != c.list || p["sent_at"] != nil || p["todo"] != c.todo || counts["waiting"] != 0.0 || counts[c.list] != 1.0 || e.listed(k, c.list) != f || e.listed(k, "waiting") != "" {
			t.Fatalf("%s: %v, counts %v", c.name, p, counts)
		}
		if it := e.item(f); e.queue(k) != "" || it["kind"] != nil || it["waiting_since"] != nil {
			t.Fatalf("%s: queue %q, the desk sees %v", c.name, e.queue(k), it)
		}
		e.desk("GET", "/queue/"+f, nil, http.StatusNotFound)
		if e.sentAt(f) == "" {
			t.Fatalf("%s: whoever failed it has cleared the click", c.name)
		}
		e.tryCancel(k, f, http.StatusConflict)
		e.edit(k, f, "again", 0, 0)
		if e.sentAt(f) != "" {
			t.Fatalf("%s: saved, and still sent in", c.name)
		}
		e.addVideo(f, "v", 5)
		e.send(k, f)
		e.judge(f, 3)
		e.exec(`DELETE FROM posts WHERE folder_id = ?`, f)
		e.exec(`DELETE FROM folders WHERE id = ?`, f)
	}
}

// Nobody clicks, nothing is judged: a submission that came to nothing stays so, whoever does what to the folder.
func TestRule_StaleSentNeverRequeues(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	stale := func(own bool) string { // an online post with a video that users see, whose edit or whose new video has failed
		f, _ := e.sent(k, "f")
		e.judge(f, 3)
		if own {
			e.edit(k, f, "x", 0, 0)
			e.exec(`UPDATE posts SET status = 2 WHERE edit_of = ?`, e.postOf(f))
			e.addVideo(f, "v", 5)
		} else {
			e.addVideo(f, "v", 2)
		}
		e.send(k, f)
		e.exec(`UPDATE posts SET status = 3 WHERE edit_of = ?`, e.postOf(f))
		e.exec(`UPDATE videos SET status = 4 WHERE folder_id = ? AND status = 2`, f)
		if e.sentAt(f) == "" || e.post(k, f)["sent_at"] != nil {
			t.Fatalf("not what this is about: %v", e.post(k, f))
		}
		return f
	}
	live := func(f string) string { return e.text(`SELECT id FROM videos WHERE folder_id = ? AND status = 3`, f) }
	for name, c := range map[string]struct {
		own bool
		do  func(f string)
	}{
		"a video uploaded":   {false, func(f string) { v, _ := e.kolVideo(k, f, 1); e.becomes(v, 5) }},
		"the draft given up": {true, func(f string) { e.kolDo(k, "DELETE", "/posts/"+f+"/draft", nil, http.StatusOK) }},
		"taken down":         {false, func(f string) { e.change(f, 0) }},
		"taken down, put back, taken down": {false, func(f string) {
			for _, grade := range []int{0, 3, 0} {
				e.change(f, grade)
			}
		}},
		"another grade":  {true, func(f string) { e.change(f, 2) }},
		"one video down": {false, func(f string) { e.judgeVideo(live(f), "x", http.StatusNoContent) }},
		"a video deleted": {false, func(f string) {
			e.deleteVideo(k, e.text(`SELECT id FROM videos WHERE folder_id = ? AND status = 4`, f), http.StatusNoContent)
		}},
		"hidden": {true, func(f string) { e.hide(k, f, true) }},
	} {
		f := stale(c.own)
		c.do(f)
		if p := e.post(k, f); e.sentAt(f) != "" || p["sent_at"] != nil || e.queue(k) != "" {
			t.Errorf("%s: sent in at %q, queue %q, the KOL sees %v", name, e.sentAt(f), e.queue(k), p)
		}
	}

	// The video fails after the takedown has looked: that is the same as if it had failed after the whole takedown, when it
	// still waited for its turn, and what was taken down is judged.
	db := newFaultDB(t)
	e.serve(db.DB)
	for _, during := range []bool{true, false} {
		f, _ := e.sent(k, "f")
		e.judge(f, 3)
		v := e.addVideo(f, "v", 2)
		e.send(k, f)
		if during {
			db.setFault(func(q string, _ []driver.NamedValue) (bool, error) {
				if strings.HasPrefix(q, "UPDATE posts SET status") {
					e.becomes(v, 4)
				}
				return true, nil
			})
		}
		e.change(f, 0)
		db.setFault(nil)
		e.becomes(v, 4)
		if p := e.post(k, f); p["list"] != "waiting" || e.queue(k) != f+":again" {
			t.Fatalf("failed during the takedown %v: %v, queue %q", during, p, e.queue(k))
		}
		e.judge(f, 3)
	}
}

// A post may be online without any video, so nothing that is done to those users see takes back an edit that waits.
func TestRule_LiveVideoNeverWithdraws(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	f, v := e.sent(k, "f")
	e.judge(f, 3)
	e.edit(k, f, "x", 0, 0)
	e.send(k, f)
	sent := e.now
	for _, do := range []func(){
		func() { e.judgeVideo(v, "x", http.StatusNoContent) },
		func() { e.judgeVideo(v, nil, http.StatusNoContent) },
		func() { e.deleteVideo(k, v, http.StatusNoContent) },
	} {
		e.now = e.now.Add(time.Minute)
		do()
		if p := e.post(k, f); e.sentAt(f) != rfc(sent) || p["sent_at"] != rfc(sent) || e.queue(k) != f+":edit" {
			t.Fatalf("%v, queue %q", p, e.queue(k))
		}
	}
	e.judge(f, 3)
	if p := e.post(k, f); p["text"] != "x" {
		t.Fatalf("%v", p)
	}
}

// Not even the desk judges what is still being transcoded: the version knows nothing of it.
func TestRule_NeverJudgedWhileTranscoding(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	f, v := e.sent(k, "f")
	held := e.verdict(f, 3, nil) // on the page, for the seconds in which it can be taken back
	e.cancel(k, f)
	added := e.addVideo(f, "added", 2)
	e.send(k, f)
	if held["version"] != e.item(f)["version"] {
		t.Fatal("not what this is about: the version has changed")
	}
	e.desk("PUT", "/queue/"+f, held, http.StatusConflict)
	e.desk("GET", "/queue/"+f, nil, http.StatusNotFound)
	if e.videoRow(v) != "5" || e.post(k, f)["list"] != "waiting" {
		t.Fatalf("video %s, %v", e.videoRow(v), e.post(k, f))
	}
	e.becomes(added, 5)
	if got := e.queue(k); got != f+":new" {
		t.Fatalf("queue %q", got)
	}
	e.desk("PUT", "/queue/"+f, held, http.StatusConflict)
}

// Putting a post back online does not take away what waits, even if nobody can judge it yet.
func TestRule_RestoreKeepsTranscoding(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	f, _ := e.sent(k, "f")
	e.judge(f, 3)
	v := e.addVideo(f, "v", 2)
	e.now = e.now.Add(time.Minute)
	e.send(k, f)
	sent := rfc(e.now)
	e.change(f, 0)
	e.change(f, 3)
	if p := e.post(k, f); p["sent_at"] != sent || e.queue(k) != "" {
		t.Fatalf("%v, queue %q", p, e.queue(k))
	}
	e.becomes(v, 5)
	if e.queue(k) != f+":videos" || e.item(f)["waiting_since"] != sent {
		t.Fatalf("queue %q for %v", e.queue(k), e.item(f))
	}
}

// What a KOL saves and does not send in is not on the reviewer's page, so it does not make a takedown fail.
func TestRule_VersionIgnoresUnsentDraft(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	f, _ := e.sent(k, "f")
	e.judge(f, 3)
	body := e.verdict(f, 0, nil)
	e.edit(k, f, "x", 0, 0)
	e.desk("PUT", "/folders/"+f+"/verdict", body, http.StatusNoContent)
	if p := e.post(k, f); p["status"] != 7.0 || p["draft"].(map[string]any)["text"] != "x" {
		t.Fatalf("%v", p)
	}
}

// beforeLock lets somebody else be quicker: it calls other just before the next statement that locks a folder for its KOL.
func beforeLock(other func()) sqlFault {
	var done atomic.Bool
	return func(q string, _ []driver.NamedValue) (bool, error) {
		if strings.Contains(q, "FROM folders WHERE id = ? AND kol_id = ? FOR UPDATE") && done.CompareAndSwap(false, true) {
			other()
		}
		return true, nil
	}
}

// Sending in and saving at once: what goes in is what the KOL had before him, or nothing.
func TestRule_SubmitVsSave(t *testing.T) {
	e := newEnv(t)
	db := newFaultDB(t)
	e.serve(db.DB)
	k := e.newKol()
	for _, online := range []bool{false, true} {
		for _, saveFirst := range []bool{false, true} {
			f := e.kolFolder(k, "f")
			if online {
				f = e.published(k)
			}
			e.addVideo(f, "v", 5)
			version := e.post(k, f)["version"].(string)
			var saved, sent int
			save := func() { saved, _ = e.tryEdit(k, f, version, "later", 0, []any{}) }
			send := func() {
				sent, _ = e.do(call{method: "PUT", path: "/api/v1/kol/posts/" + f + "/sent", token: k.token, body: map[string]any{"sent": true, "from": version}})
			}
			first, second := send, save
			if saveFirst {
				first, second = save, send
			}
			db.setFault(beforeLock(first))
			second()
			db.setFault(nil)
			p := e.post(k, f)
			text := p["text"]
			if d, ok := p["draft"].(map[string]any); ok {
				text = d["text"]
			}
			want := map[bool][2]int{false: {http.StatusConflict, http.StatusOK}, true: {http.StatusOK, http.StatusConflict}}[saveFirst]
			if [2]int{saved, sent} != want || (p["sent_at"] == nil) != saveFirst || (text == "later") != saveFirst || (p["version"] != version) != saveFirst {
				t.Fatalf("online %v, save first %v: save %d, send %d: %v", online, saveFirst, saved, sent, p)
			}
		}
	}
}

func TestRule_CancelVsVerdict(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	for i := range 20 {
		f, _ := e.sent(k, "f")
		body := e.verdict(f, []int{0, 3}[i%2], nil)
		var cancelled, judged int
		var wg sync.WaitGroup
		wg.Go(func() {
			cancelled, _ = e.do(call{method: "PUT", path: "/api/v1/kol/posts/" + f + "/sent", token: k.token, body: map[string]any{"sent": false}})
		})
		wg.Go(func() {
			judged, _ = e.do(call{method: "PUT", path: "/api/v1/review/queue/" + f, token: e.reviewer.token, body: body})
		})
		wg.Wait()
		want := map[int]string{http.StatusOK: "draft", http.StatusConflict: []string{"rejected", "published"}[i%2]}[cancelled]
		if (cancelled == http.StatusOK) == (judged == http.StatusNoContent) || cancelled+judged != map[bool]int{true: 200 + 409, false: 409 + 204}[cancelled == 200] || e.post(k, f)["list"] != want {
			t.Fatalf("cancel %d, verdict %d: %v", cancelled, judged, e.post(k, f))
		}
	}
}

// AC126: a KOL plays what is transcoded in his own folders.
func TestAC126_KolPlaysOnlyOwn(t *testing.T) {
	e := newEnv(t)
	k, other, boss := e.newKol(), e.newKol(), e.newStaff("admin")
	f := e.kolFolder(k, "f")
	v := e.addPlayableVideo(f, 3)
	get := func(suffix, token string) (int, string) {
		w := e.raw(call{method: "GET", path: "/api/v1/kol/hls/" + v + suffix, token: token})
		return w.Code, w.Body.String()
	}
	for status := 1; status <= 6; status++ {
		e.becomes(v, status)
		st, list := get(".m3u8", k.token)
		keyStatus, key := get(".key", k.token)
		if status == 1 || status == 2 || status == 4 {
			if st != http.StatusNotFound || keyStatus != http.StatusNotFound {
				t.Fatalf("status %d: m3u8 %d, key %d", status, st, keyStatus)
			}
			continue
		}
		segs := segmentsOf(list)
		if st != http.StatusOK || keyStatus != http.StatusOK || key != string(testHLSKey) || len(segs) != 3 || keyURLOf(t, list) != "https://"+kolHost+"/api/v1/kol/hls/"+v+".key" {
			t.Fatalf("status %d: m3u8 = %d %s, key = %d", status, st, list, keyStatus)
		}
		for n, seg := range segs {
			if want := media.SegmentURL(videoHost, "cdnkey", e.parseUint(v), n, e.now.Add(6*time.Hour)); seg != want {
				t.Fatalf("segment %s, want %s", seg, want)
			}
		}
	}
	expect := func(who, token string, want int) {
		t.Helper()
		for _, suffix := range []string{".m3u8", ".key"} {
			if st, body := get(suffix, token); st != want {
				t.Fatalf("%s: %s = %d %s, want %d", who, suffix, st, body, want)
			}
		}
	}
	expect("another KOL", other.token, http.StatusNotFound)
	expect("nobody", "", http.StatusUnauthorized)
	expect("a reviewer", e.anyReviewer().token, http.StatusUnauthorized)
	e.staffDo("admin", boss, "PUT", "/kols/"+k.id+"/stopped", map[string]bool{"stopped": true}, http.StatusNoContent)
	expect("one who is stopped", k.token, http.StatusUnauthorized)
}
