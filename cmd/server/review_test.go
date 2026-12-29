package main

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
)

// Contract "审核" and M7: what waits, what a verdict does, and what users see of it.

// item is what the desk sees of a folder, waiting or not.
func (e *env) item(folderID string) map[string]any {
	e.t.Helper()
	return e.desk("GET", "/folders/"+folderID, nil, http.StatusOK)
}

// queue lists the waiting folders of one KOL, as "folder:kind".
func (e *env) queue(k kolAccount) string {
	e.t.Helper()
	var out []string
	for _, it := range e.desk("GET", "/queue", nil, http.StatusOK)["items"].([]any) {
		id := it.(map[string]any)["id"].(string)
		if e.text(`SELECT kol_id FROM folders WHERE id = ?`, id) == k.id {
			item := e.desk("GET", "/queue/"+id, nil, http.StatusOK)
			if item["version"] != it.(map[string]any)["version"] {
				e.t.Fatalf("folder %s: version %v in the list, %v in the item", id, it, item["version"])
			}
			out = append(out, id+":"+item["kind"].(string))
		}
	}
	return strings.Join(out, " ")
}

// videoRow is a video's status and reason.
func (e *env) videoRow(id string) string {
	e.t.Helper()
	return e.text(`SELECT CONCAT(status, COALESCE(reason, '')) FROM videos WHERE id = ?`, id)
}

func (e *env) judgeVideo(id string, reason any, want int) {
	e.t.Helper()
	e.desk("PUT", "/videos/"+id+"/verdict", map[string]any{"reason": reason}, want)
}

func (e *env) verdictRows(folderID string) string {
	e.t.Helper()
	return e.text(`SELECT COUNT(*) FROM verdicts WHERE folder_id = ?`, folderID)
}

// sent makes a folder with a transcoded video and sends it in.
func (e *env) sent(k kolAccount, name string) (folderID, video string) {
	e.t.Helper()
	folderID = e.kolFolder(k, name)
	video = e.addVideo(folderID, "v", 5)
	e.send(k, folderID)
	return folderID, video
}

// again puts what was turned down back into the queue, as it is now.
func (e *env) again(folderID string, want int) {
	e.t.Helper()
	e.desk("POST", "/folders/"+folderID+"/again", map[string]any{"version": e.item(folderID)["version"]}, want)
}

// tryChange is change where another answer than yes is expected.
func (e *env) tryChange(folderID string, grade, want int) {
	e.t.Helper()
	e.desk("PUT", "/folders/"+folderID+"/verdict", e.verdict(folderID, grade, nil), want)
}

// AC89: nobody but a reviewer brings anything before the users: not a finished post, not a finished video, not the click
// that sends them in.
func TestAC89_OnlyVerdictPublishes(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser()
	e.setExpiry(u.id, e.now.Add(24*time.Hour))
	f := e.kolFolder(k, "f")
	v := e.addPlayableVideo(f, 1)
	e.exec(`UPDATE videos SET status = 5, ready_at = NULL, published_at = NULL WHERE id = ?`, v)
	for _, c := range []struct{ list, queue string }{{"draft", ""}, {"waiting", f + ":new"}} {
		if c.list == "waiting" {
			e.send(k, f)
		}
		if got := e.feedIDs("?kol_id=" + k.id); got != "" {
			t.Fatalf("%s: feed shows %s", c.list, got)
		}
		st, out := e.do(call{method: "GET", path: "/api/v1/folders/" + f, token: u.token})
		expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
		st, out = e.save(u.token, f)
		expectErr(t, st, out, http.StatusConflict, "NOT_SAVABLE")
		st, out = e.play(u.token, v)
		expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
		if p := e.post(k, f); p["list"] != c.list || p["reason"] != nil {
			t.Fatalf("the KOL sees %v, want it in %s", p, c.list)
		}
		if got := e.queue(k); got != c.queue {
			t.Fatalf("%s: queue %q", c.list, got)
		}
	}
	e.judge(f, 3)
	if got := e.feedIDs("?kol_id=" + k.id); got != f {
		t.Fatalf("feed shows %q after the verdict", got)
	}
	st, out := e.save(u.token, f)
	expectSaved(t, st, out)
	if got := ids(e.list(u.token, "/api/v1/saves/"+f+"/videos"), "id"); got != v {
		t.Fatalf("videos %s, want %s", got, v)
	}
	e.playURL(u.token, v)
	if got := e.queue(k); got != "" {
		t.Fatalf("queue %q after the verdict", got)
	}
}

// AC90: a no needs its reason, the KOL reads it, and what he sends in then comes back to the desk with it.
func TestAC90_RefusedAndSentInAgain(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	f, v := e.sent(k, "f")
	body := e.verdict(f, 0, nil)
	for _, reason := range []any{nil, "", "  ", strings.Repeat("字", 51)} {
		body["reason"] = reason
		out := e.desk("PUT", "/queue/"+f, body, http.StatusBadRequest)
		if out["error"].(map[string]any)["field"] != "reason" {
			t.Fatalf("reason %v: %v", reason, out)
		}
	}
	for _, grade := range []any{nil, -1, 4} {
		bad := map[string]any{"version": body["version"], "grade": grade, "reason": "x"}
		if out := e.desk("PUT", "/queue/"+f, bad, http.StatusBadRequest); out["error"].(map[string]any)["field"] != "grade" {
			t.Fatalf("grade %v: %v", grade, out)
		}
	}
	reason := strings.Repeat("字", 50)
	body["reason"] = " " + reason + " "
	e.now = e.now.Add(time.Minute)
	judged := e.now
	e.desk("PUT", "/queue/"+f, body, http.StatusNoContent)
	if p := e.post(k, f); p["list"] != "rejected" || p["status"] != 7.0 || p["reason"] != reason || p["published_at"] != nil || p["was_live"] != false {
		t.Fatalf("the KOL sees %v", p)
	}
	if got := e.videoRow(v); got != "5" || e.queue(k) != "" {
		t.Fatalf("video %s, queue %q: it waits with the post, for nobody", got, e.queue(k))
	}
	e.now = e.now.Add(time.Minute)
	e.edit(k, f, "better", 0, 0)
	if got := e.queue(k); got != "" {
		t.Fatalf("saved, not sent in: queue %q", got)
	}
	e.send(k, f)
	if p := e.post(k, f); p["list"] != "waiting" || p["reason"] != reason || p["draft"].(map[string]any)["text"] != "better" {
		t.Fatalf("sent in again, the KOL sees %v", p)
	}
	if got := e.queue(k); got != f+":again" {
		t.Fatalf("queue %q", got)
	}
	it := e.item(f)
	r, _ := it["rejected"].(map[string]any)
	if r["reason"] != reason || r["by"] != e.reviewer.name || r["at"] != rfc(judged) || it["again"] != false || it["text"] != "better" {
		t.Fatalf("%v", it)
	}
	e.judge(f, 3)
	if it, p := e.item(f), e.post(k, f); it["rejected"] != nil || p["list"] != "published" || p["reason"] != nil || p["draft"] != nil || p["text"] != "better" {
		t.Fatalf("after it passed: %v, the KOL sees %v", it, p)
	}
}

// AC91: an edit turned down changes nothing for the users.
func TestAC91_RejectedEditKeepsOld(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	k := we.newKol()
	f := we.livePost(k, 1, 2)
	before := we.post(k, f)
	feed := func() any {
		t.Helper()
		_, out := we.do(call{host: findHost, method: "GET", path: "/api/v1/feed?kol_id=" + k.id})
		return fmt.Sprint(out["items"])
	}
	seen := feed()
	_, tokens := we.edit(k, f, "worse", 1, 2, 0)
	we.uploadAll(tokens, png, "")
	draft := we.draftOf(f)
	v := we.addVideo(f, "sent in with it", 5)
	we.send(k, f)
	sent := we.now
	if got := we.queue(k); got != f+":edit" {
		t.Fatalf("queue %q", got)
	}
	we.now = we.now.Add(time.Minute)
	we.judge(f, 0)
	refused := func() {
		t.Helper()
		we.expectUntouched(k, f, before, 7.0)
		if feed() != seen {
			t.Fatalf("users see %v, before the edit %v", feed(), seen)
		}
		if p := we.post(k, f); p["draft"].(map[string]any)["reason"] != "画质差" || we.videoRow(v) != "5" || we.queue(k) != "" {
			t.Fatalf("the KOL sees %v, the new video is %s, queue %q", p, we.videoRow(v), we.queue(k))
		}
	}
	refused()

	// Judged wrong: once more, at its old place in the queue. The KOL can take it back, and the reviewer put it there again.
	for _, end := range []func(){func() { we.cancel(k, f) }, func() { we.judge(f, 0) }} {
		if it := we.item(f); it["again"] != true || it["status"] != 5.0 {
			t.Fatalf("%v", it)
		}
		we.again(f, http.StatusNoContent)
		if p := we.post(k, f); we.queue(k) != f+":edit" || p["sent_at"] != rfc(sent) || p["list"] != "published" {
			t.Fatalf("queue %q, the KOL sees %v", we.queue(k), p)
		}
		we.again(f, http.StatusConflict)
		end()
		refused()
	}

	// Taken down after that: the edit cannot go back, for the reviewer would see the post. That can come back by itself, but
	// not while the edit waits.
	we.change(f, 0)
	if we.item(f)["again"] != false {
		t.Fatal("the post and its edit are both turned down, and it is offered")
	}
	we.again(f, http.StatusConflict)
	we.change(f, 3)
	refused()
	we.change(f, 0)
	we.send(k, f)
	we.tryChange(f, 3, http.StatusConflict)
	we.cancel(k, f)

	// Another edit takes the place of the one that was turned down.
	we.edit(k, f, "better", 1, 2, 0, 1)
	we.waitNoFiles(we.postPrefix(draft))
	if p := we.post(k, f); we.rows(`edit_of = ?`, we.postOf(f)) != 1 || p["draft"].(map[string]any)["reason"] != "画质差" || p["draft"].(map[string]any)["status"] != 4.0 {
		t.Fatalf("%d draft rows, the KOL sees %v", we.rows(`edit_of = ?`, we.postOf(f)), p)
	}
	we.change(f, 3) // a draft that is not sent in keeps nothing from coming back
	we.expectUntouched(k, f, before, 4.0)
	we.pass(k, f)
	if p := we.post(k, f); p["text"] != "better" || p["status"] != 5.0 || p["draft"] != nil || p["reason"] != nil || we.videoRow(v) != "3" {
		t.Fatalf("passed: %v, video %s", p, we.videoRow(v))
	}
}

// AC92: nobody sees a new video before it has passed; then the post's time is that of the click that sent it in.
func TestAC92_VideoAddedLater(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser()
	e.setExpiry(u.id, e.now.Add(24*time.Hour))
	f := e.published(k)
	id := e.postOf(f)
	e.save(u.token, f)
	published := e.post(k, f)["published_at"]
	later := func() { e.now = e.now.Add(time.Hour) }
	later()
	v := e.addVideo(f, "new", 5)
	saved := func() map[string]any { t.Helper(); return e.list(u.token, "/api/v1/saves")[0] }
	unseen := func(queue string) {
		t.Helper()
		if s := saved(); s["video_count"] != 0.0 || s["has_update"] != false || len(e.list(u.token, "/api/v1/saves/"+f+"/videos")) != 0 {
			t.Fatalf("a saver sees a video nobody has reviewed: %v", s)
		}
		st, out := e.play(u.token, v)
		expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
		if p := e.post(k, f); p["published_at"] != published || p["list"] != "published" || e.queue(k) != queue {
			t.Fatalf("the KOL sees %v, queue %q", p, e.queue(k))
		}
	}
	unseen("")
	later()
	e.send(k, f)
	sent := e.now
	unseen(f + ":videos")
	later()
	e.judge(f, 2)
	if s := saved(); s["video_count"] != 1.0 || s["has_update"] != true {
		t.Fatalf("after it passed a saver sees %v", s)
	}
	if got := e.text(`SELECT grade FROM posts WHERE id = ?`, id); got != "2" { // of the post as it is now
		t.Fatalf("grade %s", got)
	}
	if p := e.post(k, f); p["published_at"] != rfc(sent) || e.postOf(f) != id {
		t.Fatalf("published at %v, want %s", p["published_at"], rfc(sent))
	}
}

// Every line of the table in "审核台的结论".
func TestRule_VideoStatesAfterVerdict(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser()
	for _, c := range []struct {
		name          string
		online, draft bool // when it was judged
		grade         int
		want          string // of a playable video (offline: one that was), a new one, one turned down, a failed one; then the first three, marked
	}{
		{"an edit passes", true, true, 3, "3 3 6old 4 | 6own 6own 3"},
		{"an edit is turned down", true, true, 0, "3 5 6old 4 | 6own 6own 6old"},
		{"new videos of an online post pass", true, false, 3, "3 3 6old 4 | 6own 6own 3"},
		{"new videos of an online post are turned down", true, false, 0, "3 6画质差 6old 4 | 6own 6own 6画质差"},
		{"a post passes", false, false, 3, "3 3 6old 4 | 6own 6own 3"},
		{"a post is turned down", false, false, 0, "5 5 6old 4 | 6own 6own 5"},
	} {
		f := e.published(k)
		e.save(u.token, f)
		var v []string
		for range 2 {
			v = append(v, e.addVideo(f, "playable", 3), e.addVideo(f, "new", 5), e.addVideo(f, "refused", 6), e.addVideo(f, "failed", 4))
		}
		was := e.now
		// One of the refused was online before, so its folder must not read as taken down (it would leave all who saved it).
		e.exec(`UPDATE videos SET reason = 'old', ready_at = ?, published_at = ? WHERE id IN (?, ?)`, was, was, v[2], v[6])
		if !c.online {
			e.change(f, 0)
		}
		if c.draft {
			e.edit(k, f, "x", 0, 0)
		}
		e.now = e.now.Add(time.Minute)
		sent := e.now
		e.send(k, f)
		for _, id := range []string{v[3], "x"} {
			if out := e.desk("PUT", "/queue/"+f, e.verdict(f, 3, map[string]any{id: "own"}), http.StatusBadRequest); out["error"].(map[string]any)["field"] != "videos" {
				t.Fatalf("video %s: %v", id, out)
			}
		}
		e.now = e.now.Add(time.Minute)
		e.desk("PUT", "/queue/"+f, e.verdict(f, c.grade, map[string]any{v[4]: "own", v[5]: " own ", v[6]: nil}), http.StatusNoContent)
		if p := e.post(k, f); (p["status"] == 5.0) != (c.online || c.grade > 0) || p["sent_at"] != nil {
			t.Errorf("%s: the post is %v", c.name, p)
		}
		var got [8]string
		for i := range v {
			got[i] = e.videoRow(v[i])
		}
		if s := strings.Join(got[:4], " ") + " | " + strings.Join(got[4:7], " "); s != c.want {
			t.Errorf("%s: %s, want %s", c.name, s, c.want)
		}
		if saves := ids(e.list(u.token, "/api/v1/saves"), "folder_id"); slices.Contains(strings.Split(saves, ","), f) != (c.online || c.grade > 0) {
			t.Errorf("%s: a saver has %s", c.name, saves)
		}
		times := func(id string) string {
			return e.text(`SELECT CONCAT_WS(' ', DATE_FORMAT(ready_at, '%Y-%m-%dT%TZ'), DATE_FORMAT(published_at, '%Y-%m-%dT%TZ')) FROM videos WHERE id = ?`, id)
		}
		// Both once and for all: a video that comes back is not new.
		for i, want := range map[int]string{0: rfc(was) + " " + rfc(was), 1: rfc(e.now) + " " + rfc(sent), 6: rfc(was) + " " + rfc(was)} {
			if got[i] == "3" && times(v[i]) != want {
				t.Errorf("%s: video %d has the times %s, want %s", c.name, i, times(v[i]), want)
			}
		}
		// One that was turned down at once and is let through later has them too.
		if e.post(k, f)["status"] == 5.0 {
			e.now = e.now.Add(time.Minute)
			e.judgeVideo(v[5], nil, http.StatusNoContent)
			if want := rfc(e.now) + " " + rfc(sent); times(v[5]) != want {
				t.Errorf("%s: let through later: %s, want %s", c.name, times(v[5]), want)
			}
		}
	}
	// A video of another folder.
	f, _ := e.sent(k, "f")
	_, other := e.sent(k, "g")
	if out := e.desk("PUT", "/queue/"+f, e.verdict(f, 3, map[string]any{other: "own"}), http.StatusBadRequest); out["error"].(map[string]any)["field"] != "videos" {
		t.Fatalf("%v", out)
	}
}

// AC93: one video, judged after the post.
func TestAC93_VideoVerdictNeedsLivePost(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser()
	f := e.kolFolder(k, "f")
	v := e.addVideo(f, "v", 5)
	e.judgeVideo(v, "x", http.StatusConflict) // nobody has sent it in
	e.send(k, f)
	e.judgeVideo(v, "x", http.StatusConflict) // it waits with its post
	e.judge(f, 3)
	e.save(u.token, f)
	count := func() any { t.Helper(); return e.list(u.token, "/api/v1/saves")[0]["video_count"] }
	e.now = e.now.Add(time.Minute)
	e.judgeVideo(v, nil, http.StatusConflict) // it is not turned down
	e.judgeVideo(v, "画质差", http.StatusNoContent)
	if videos := e.list(k.token, "/api/v1/kol/folders/"+f+"/videos"); videos[0]["status"] != 6.0 || videos[0]["reason"] != "画质差" || count() != 0.0 {
		t.Fatalf("the KOL sees %v, a saver %v videos", videos[0], count())
	}
	e.judgeVideo(v, "画质差", http.StatusConflict)
	e.judgeVideo(v, nil, http.StatusNoContent)
	if videos := e.list(k.token, "/api/v1/kol/folders/"+f+"/videos"); videos[0]["status"] != 3.0 || videos[0]["reason"] != nil || count() != 1.0 {
		t.Fatalf("the KOL sees %v, a saver %v videos", videos[0], count())
	}
	if e.list(u.token, "/api/v1/saves")[0]["has_update"] != false {
		t.Fatal("a video that is back counts as new")
	}
	e.change(f, 0)
	e.judgeVideo(v, "x", http.StatusConflict)
	e.change(f, 3)
	e.judgeVideo(v, "x", http.StatusNoContent)
	e.change(f, 0)
	e.judgeVideo(v, nil, http.StatusConflict)
	if got := e.videoRow(v); got != "6x" {
		t.Fatalf("the video is %s", got)
	}
	e.judgeVideo("999999999", "x", http.StatusNotFound)
	if out := e.desk("PUT", "/videos/"+v+"/verdict", map[string]any{"reason": " "}, http.StatusBadRequest); out["error"].(map[string]any)["field"] != "reason" {
		t.Fatalf("an empty reason: %v", out)
	}
}

// AC94: a no takes the whole folder from everybody, whatever its KOL does then, until it passes or is put back.
func TestAC94_TakedownHidesFolder(t *testing.T) {
	for _, c := range []struct {
		name             string
		hidden, restored bool
	}{{"online, then passed", false, false}, {"hidden, then put back", true, true}} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			k, u, other := e.newKol(), e.createUser(), e.createUser()
			e.setExpiry(u.id, e.now.Add(24*time.Hour))
			f := e.published(k)
			v := e.addPlayableVideo(f, 1)
			e.now = e.now.Add(time.Minute)
			_, second := e.folderWithPost(5)
			for _, folder := range []string{f, second} {
				if st, out := e.save(u.token, folder); st != http.StatusNoContent {
					t.Fatalf("save = %d %v", st, out)
				}
				e.now = e.now.Add(time.Minute)
			}
			e.pinFolder(u, f, true)
			list := e.playURL(u.token, v)
			key := keyURLOf(t, expectM3u8(t, e.fetch(list), 1))
			saves := func() string { t.Helper(); return ids(e.list(u.token, "/api/v1/saves"), "folder_id") }
			gone := func(when string) {
				t.Helper()
				if got := saves(); got != second {
					t.Fatalf("%s: a saver has %s, want %s", when, got, second)
				}
				if got := e.list(u.token, "/api/v1/saves/"+f+"/videos"); len(got) != 0 {
					t.Fatalf("%s: videos %v", when, got)
				}
				st, out := e.play(u.token, v)
				expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
				expectHLSErr(t, e.fetch(list), http.StatusNotFound, "NOT_FOUND")
				expectHLSErr(t, e.fetch(key), http.StatusNotFound, "NOT_FOUND")
				st, out = e.save(other.token, f)
				expectErr(t, st, out, http.StatusConflict, "NOT_SAVABLE")
				if got := e.feedIDs("?kol_id=" + k.id); got != "" {
					t.Fatalf("%s: feed %s", when, got)
				}
			}

			if c.hidden {
				e.hide(k, f, true)
			}
			e.change(f, 0)
			gone("taken down")
			e.tryChange(f, 0, http.StatusConflict)
			e.judgeVideo(v, "x", http.StatusConflict)
			// A saver's own doings go on: he saves it again.
			if st, out := e.save(u.token, f); st != http.StatusNoContent {
				t.Fatalf("save again = %d %v", st, out)
			}
			e.exec(`UPDATE user_saves SET saved_at = saved_at - INTERVAL 1 HOUR WHERE folder_id = ?`, f)
			e.now = e.now.Add(time.Minute)
			added := e.addVideo(f, "new", 5)
			gone("a video added")
			e.send(k, f)
			gone("sent in")
			if got := e.queue(k); got != f+":again" {
				t.Fatalf("queue %q", got)
			}
			e.judge(f, 0)
			gone("turned down again")
			if c.restored {
				e.change(f, 3) // the new one, which nobody has let through, stays where it is
			} else {
				e.send(k, f)
				// The new one is not what this is about, and would be an update.
				e.desk("PUT", "/queue/"+f, e.verdict(f, 3, map[string]any{added: "x"}), http.StatusNoContent)
			}
			if got := saves(); got != second+","+f {
				t.Fatalf("after it is back a saver has %s, want %s,%s", got, second, f)
			}
			for _, s := range e.list(u.token, "/api/v1/saves") {
				if s["folder_id"] == f && (s["pinned"] != true || s["has_update"] != false || s["video_count"] != 1.0) {
					t.Fatalf("it came back as %v", s)
				}
			}
			e.playURL(u.token, v)
			if got := e.feedIDs("?kol_id=" + k.id); got != f {
				t.Fatalf("feed %q", got)
			}
		})
	}
	// Nothing but an online post can be taken down or graded.
	e := newEnv(t)
	k := e.newKol()
	f := e.kolFolder(k, "f")
	v := e.addVideo(f, "v", 5)
	for _, when := range []string{"a draft", "sent in"} {
		for grade := range 4 {
			e.tryChange(f, grade, http.StatusConflict)
		}
		e.judgeVideo(v, "x", http.StatusConflict)
		if e.verdictRows(f) != "0" {
			t.Fatalf("%s: a verdict was written", when)
		}
		e.send(k, f)
	}
}

// A folder whose videos all wait for their first verdict is empty, but not gone.
func TestRule_FolderOfNewVideosStays(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser()
	f, g := e.published(k), e.published(k)
	v := e.addPlayableVideo(g, 1)
	e.save(u.token, f)
	e.save(u.token, g)
	e.addVideo(f, "new", 5)
	for _, down := range []bool{false, true} { // nothing in it to take from anybody
		if down {
			e.change(f, 0)
			e.change(g, 0)
		}
		want := map[bool]string{false: g + "," + f, true: f}[down]
		if s := e.list(u.token, "/api/v1/saves"); ids(s, "folder_id") != want || s[len(s)-1]["video_count"] != 0.0 {
			t.Fatalf("taken down %v: saves = %v", down, s)
		}
	}
	e.kolDo(k, "DELETE", "/videos/"+v, nil, http.StatusNoContent)
	if s := e.list(u.token, "/api/v1/saves"); ids(s, "folder_id") != g+","+f || s[0]["video_count"] != 0.0 {
		t.Fatalf("taken down and empty: saves = %v", s)
	}
}

// AC95: the end of a takedown lets out what it took away, at its old time.
func TestAC95_RestoreOnlySeenVideos(t *testing.T) {
	e := newEnv(t)
	k, u, boss := e.newKol(), e.createUser(), e.newStaff("admin")
	f, seen := e.sent(k, "f")
	e.judge(f, 3)
	e.now = e.now.Add(time.Minute)
	e.save(u.token, f)
	before := e.post(k, f)
	ready := e.text(`SELECT ready_at FROM videos WHERE id = ?`, seen)
	e.now = e.now.Add(time.Hour)
	e.change(f, 0)
	added := e.addVideo(f, "added", 5)
	if p := e.post(k, f); p["list"] != "rejected" || p["reason"] != "画质差" || p["published_at"] != nil || p["was_live"] != true {
		t.Fatalf("taken down: %v", p)
	}
	stop := func(stopped bool) {
		t.Helper()
		e.staffDo("admin", boss, "PUT", "/kols/"+k.id+"/stopped", map[string]bool{"stopped": stopped}, http.StatusNoContent)
	}
	stop(true)
	e.tryChange(f, 2, http.StatusConflict)
	stop(false)
	e.exec(`UPDATE kols SET token_hash = UNHEX(SHA2(CONCAT('kol:', ?), 256)) WHERE id = ?`, k.token, k.id)
	e.send(k, f) // the new video waits, and goes on waiting
	e.change(f, 2)
	if p := e.post(k, f); p["status"] != 5.0 || p["reason"] != nil || p["published_at"] != before["published_at"] || e.item(f)["live"].(map[string]any)["grade"] != 2.0 {
		t.Fatalf("back: %v", p)
	}
	if e.videoRow(seen) != "3" || e.videoRow(added) != "5" || e.text(`SELECT ready_at FROM videos WHERE id = ?`, seen) != ready {
		t.Fatalf("seen %s, added %s, ready %s", e.videoRow(seen), e.videoRow(added), ready)
	}
	if s := e.list(u.token, "/api/v1/saves"); len(s) != 1 || s[0]["has_update"] != false || s[0]["video_count"] != 1.0 {
		t.Fatalf("saves = %v", s)
	}
	if got := e.queue(k); got != f+":videos" {
		t.Fatalf("queue %q", got)
	}
	// What was turned down by mistake passes the same way, with the videos the reviewer had before him.
	g, v := e.sent(k, "g")
	sent := e.now
	e.now = e.now.Add(time.Minute)
	e.judge(g, 0)
	later := e.addVideo(g, "later", 5)
	e.change(g, 3)
	if p := e.post(k, g); p["status"] != 5.0 || p["published_at"] != rfc(sent) || e.videoRow(v) != "3" || e.videoRow(later) != "5" {
		t.Fatalf("passed after all: %v, video %s, the one added later %s", p, e.videoRow(v), e.videoRow(later))
	}
	if got := e.text(`SELECT CONCAT(ready_at = ?, published_at = ?) FROM videos WHERE id = ?`, e.now, sent, v); got != "11" {
		t.Fatalf("the video has other times than now and %s: %s", sent, got)
	}
}

// AC117: the time of the click that sent in the newest video users can see, and never before that of the click after which
// the folder passed first.
func TestAC117_PublishedAt(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	f := we.kolFolder(k, "f")
	hour := func() time.Time { we.now = we.now.Add(time.Hour); return we.now }
	upload := func() string { hour(); return we.addVideo(f, "v", 5) }
	send := func() time.Time { at := hour(); we.send(k, f); return at }
	// The desk says before what the time of a post that is not online will be.
	pass := func() {
		t.Helper()
		hour()
		offline, told := we.post(k, f)["published_at"] == nil, we.item(f)["publish_at"]
		we.judge(f, 3)
		if p := we.post(k, f); (told != nil) != offline || offline && told != p["published_at"] || we.item(f)["publish_at"] != nil {
			t.Fatalf("published at %v, the desk said %v", p["published_at"], told)
		}
	}
	expect := func(when string, want time.Time) {
		t.Helper()
		hour()
		if p := we.post(k, f); p["published_at"] != rfc(want) {
			t.Fatalf("%s: published at %v, want %s", when, p["published_at"], rfc(want))
		}
	}
	video := func(id string) string { return "/videos/" + id }
	early := upload()
	for range 2 {
		send()
		hour()
		we.judge(f, 0)
	}
	first := send()
	pass()
	expect("turned down twice, then passed", first)
	added := upload()
	send()
	we.cancel(k, f)
	second := send()
	pass()
	expect("a video added, sent in, called back and sent in", second)
	newest := upload()
	expect("another one there", second)
	third := send()
	expect("and sent in", second)
	pass()
	expect("and passed", third)
	we.edit(k, f, "new words", 0, 0)
	expect("a draft saved", third)
	send()
	pass()
	expect("edited", third)
	we.edit(k, f, "newer words", 0, 0)
	send()
	we.desk("PUT", "/queue/"+f, we.verdict(f, 0, map[string]any{newest: "x"}), http.StatusNoContent)
	expect("an edit turned down, and the newest video with it", second)
	we.judgeVideo(newest, nil, http.StatusNoContent)
	we.kolDo(k, "DELETE", "/posts/"+f+"/draft", nil, http.StatusOK)
	expect("the video let through, the edit given up", third)
	for _, hidden := range []bool{true, false} {
		we.hide(k, f, hidden)
		expect("hidden and shown", third)
	}
	we.pin(k, f, true)
	we.kolDo(k, "PATCH", "/folders/"+f, map[string]string{"name": "g"}, http.StatusOK)
	we.kolDo(k, "PATCH", video(newest), map[string]string{"title": "w"}, http.StatusOK)
	we.kolDo(k, "PUT", "/folders/"+f+"/video-order", map[string][]string{"video_ids": {newest, early, added}}, http.StatusNoContent)
	we.uploadAll([]string{we.coverToken(k, early)}, makeImage(t, "cover.png", 32, 18), "")
	expect("pinned, renamed, in another order, with another cover", third)

	we.judgeVideo(newest, "x", http.StatusNoContent)
	expect("the newest video turned down", second)
	we.judgeVideo(newest, nil, http.StatusNoContent)
	expect("and let through", third)
	we.kolDo(k, "DELETE", video(early), nil, http.StatusNoContent)
	expect("an old video deleted", third)
	we.kolDo(k, "DELETE", video(newest), nil, http.StatusNoContent)
	expect("the newest deleted", second)
	we.change(f, 0)
	hour()
	we.change(f, 1)
	expect("taken down and put back", second)
	we.change(f, 0)
	send()
	pass()
	expect("taken down, sent in and passed as it was", second)
	we.change(f, 0)
	refused := upload()
	send()
	hour()
	we.desk("PUT", "/queue/"+f, we.verdict(f, 0, map[string]any{refused: "x"}), http.StatusNoContent)
	we.kolDo(k, "DELETE", video(refused), nil, http.StatusNoContent)
	latest := upload()
	fourth := send()
	pass()
	expect("taken down, and with a new video when it passed", fourth)
	upload()
	send()
	we.judge(f, 0)
	expect("new videos turned down", fourth)
	for _, id := range []string{latest, added} {
		we.kolDo(k, "DELETE", video(id), nil, http.StatusNoContent)
	}
	expect("no video left", first)
	we.change(f, 0)
	we.change(f, 2)
	expect("taken down and put back without one", first)

	// Turned down, and then a reviewer thought better of it: it still counts from the click.
	f = we.kolFolder(k, "g")
	only := upload()
	click := send()
	hour()
	we.judge(f, 0)
	hour()
	we.change(f, 3)
	expect("turned down, then put online", click)
	we.kolDo(k, "DELETE", video(only), nil, http.StatusNoContent)
	expect("and its only video deleted", click)
}

// AC96: a grade is worth hours in 推荐 and nothing anywhere else. A page further on, a changed grade loses and repeats
// none of the others.
func TestAC96_RankFeedPaging(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	e.exec(`UPDATE posts SET status = 6 WHERE status = 5`) // what other tests leave behind
	e.published(k)                                         // older than all others, for the last page
	e.now = e.now.Add(time.Hour)
	bonus := []int{0, 12, 6, 0}
	at := map[int]string{} // folders by rank, in hours from now
	for i, c := range []struct{ hour, grade int }{{0, 3}, {1, 1}, {2, 2}, {3, 3}, {6, 3}, {7, 3}, {9, 2}, {11, 3}} {
		start := e.now
		e.now = e.now.Add(time.Duration(c.hour) * time.Hour)
		f, _ := e.sent(k, fmt.Sprint(i))
		e.judge(f, c.grade)
		at[c.hour+bonus[c.grade]] = f
		e.now = start
	}
	e.now = e.now.Add(100 * time.Hour)
	order := func(ranks ...int) string {
		var out []string
		for _, r := range ranks {
			out = append(out, at[r])
		}
		return strings.Join(out, ",")
	}
	want := order(15, 13, 11, 8, 7, 6, 3, 0)
	pages := func(path string, c call, key func(map[string]any) []string, after1 func()) string {
		t.Helper()
		var got []string
		cursor := ""
		for page := range 4 {
			c.method, c.path = "GET", path+"limit=2"+cursor
			st, out := e.do(c)
			if st != http.StatusOK || len(out["items"].([]any)) != 2 {
				t.Fatalf("%s = %d %v", c.path, st, out)
			}
			got = append(got, key(out)...)
			cursor = fmt.Sprint("&cursor=", out["next_cursor"])
			if page == 0 && after1 != nil {
				after1()
			}
		}
		return strings.Join(got, ",")
	}
	feed := call{host: findHost}
	if got := pages("/api/v1/feed?", feed, folderIDs, nil); got != want {
		t.Fatalf("feed %s, want %s", got, want)
	}
	if got := pages("/api/v1/review/live?", call{token: e.reviewer.token}, rowIDs, nil); got != want {
		t.Fatalf("live %s, want %s", got, want)
	}
	u := e.createUser()
	token := e.discoverToken(u)
	e.follow("PUT", k.id, token)
	for _, query := range []string{"kol_id=" + k.id, "following=1"} {
		if got := pages("/api/v1/feed?"+query+"&", call{host: findHost, token: token}, folderIDs, nil); got != order(11, 15, 7, 6, 3, 8, 13, 0) {
			t.Fatalf("%s: %s, want the newest first", query, got)
		}
	}
	// The place of the last post of a page is its grade, which users do not learn from the cursor either.
	_, out := e.do(call{host: findHost, method: "GET", path: "/api/v1/feed?limit=1"})
	cursor := out["next_cursor"].(string)
	plain, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(plain), "|") {
		t.Fatalf("the cursor tells %q", plain)
	}
	for _, bad := range []string{base64.RawURLEncoding.EncodeToString([]byte("2030-01-01T00:00:00Z|1")), cursor[:len(cursor)-3] + "AAA", base64.RawURLEncoding.EncodeToString([]byte("AAAA"))} {
		st, out := e.do(call{host: findHost, method: "GET", path: "/api/v1/feed?cursor=" + bad})
		expectErr(t, st, out, http.StatusBadRequest, "INVALID_ARGUMENT")
	}
	// One of the last page becomes the first of all.
	got := pages("/api/v1/feed?", feed, folderIDs, func() { e.change(at[6], 1) })
	if want := order(15, 13, 11, 8, 7, 3, 0); !strings.HasPrefix(got, want) {
		t.Fatalf("with a grade changed on the way: %s, want %s and then others", got, want)
	}
	if got := strings.Split(pages("/api/v1/feed?", feed, folderIDs, nil), ",")[0]; got != at[6] {
		t.Fatalf("the first is %s, want %s", got, at[6])
	}
}

// AC98: who waits, why, and in which order: that of the clicks, however long it took to process the files since.
func TestAC98_QueueRules(t *testing.T) {
	e := newEnv(t)
	k, boss := e.newKol(), e.newStaff("admin")
	next := func() { e.now = e.now.Add(time.Minute) }
	passed := func(name string) (folder, video string) {
		folder, video = e.sent(k, name)
		e.judge(folder, 3)
		return folder, video
	}
	last := e.kolFolder(k, "made first, sent in last")
	e.addVideo(last, "v", 5)
	withVideo, _ := passed("video added")
	edited, _ := passed("edited")
	both, _ := passed("edited and video added")
	hidden, _ := passed("hidden, video added")
	e.hide(k, hidden, true)
	down, _ := passed("taken down")
	e.change(down, 0)
	refused, _ := e.sent(k, "refused")
	e.judge(refused, 0)

	var want []string
	send := func(folder, kind string) {
		next()
		e.send(k, folder)
		want = append(want, folder+":"+kind)
	}
	fresh := e.kolFolder(k, "new")
	e.addVideo(fresh, "v", 5)
	send(fresh, "new")
	added := e.addVideo(hidden, "v", 5)
	send(hidden, "videos")
	e.edit(k, both, "x", 0, 0)
	e.addVideo(both, "v", 5)
	send(both, "edit")
	send(refused, "again")
	transcoding := e.kolFolder(k, "transcoding")
	e.addVideo(transcoding, "done", 5)
	busy := e.addVideo(transcoding, "v", 2)
	send(transcoding, "new")
	e.addVideo(withVideo, "v", 5)
	send(withVideo, "videos")
	e.edit(k, edited, "x", 0, 0)
	send(edited, "edit")
	send(down, "again")
	e.addVideo(last, "failed", 4)
	send(last, "new")

	// Not in it: what nobody has sent in, what is still being processed, and what has nothing left to judge.
	draft := e.kolFolder(k, "draft")
	e.addVideo(draft, "v", 5)
	unsent, _ := passed("edited, not sent in")
	e.edit(k, unsent, "x", 0, 0)
	film, _ := e.sent(k, "film")
	e.exec(`UPDATE posts SET status = 2, media_type = 2, media_count = 1 WHERE folder_id = ?`, film)
	nothing, v := e.sent(k, "its only video failed")
	e.exec(`UPDATE videos SET status = 4 WHERE id = ?`, v)
	quiet, _ := passed("nothing new")
	out := []string{draft, unsent, film, nothing, quiet}
	expect := func(when string, want []string, absent ...string) {
		t.Helper()
		if got := e.queue(k); got != strings.Join(want, " ") {
			t.Fatalf("%s: queue\n%s, want\n%s", when, got, strings.Join(want, " "))
		}
		for _, folder := range absent {
			e.desk("GET", "/queue/"+folder, nil, http.StatusNotFound)
			if it := e.item(folder); it["kind"] != nil || it["waiting_since"] != nil || it["publish_at"] != nil {
				t.Fatalf("%s: %v does not wait", when, it)
			}
			e.desk("PUT", "/queue/"+folder, e.verdict(folder, 3, nil), http.StatusConflict)
		}
	}
	i := slices.Index(want, transcoding+":new")
	expect("one transcoding", slices.Concat(want[:i], want[i+1:]), append(out, transcoding)...)
	next()
	e.exec(`UPDATE videos SET status = 5 WHERE id = ?`, busy)
	expect("transcoded", want, out...)
	if since := e.item(transcoding)["waiting_since"]; since == rfc(e.now) || since != e.post(k, transcoding)["sent_at"] {
		t.Fatalf("it waits since %v", since)
	}

	// What was added to a hidden post does not bring it out.
	e.judge(hidden, 3)
	if p := e.post(k, hidden); p["list"] != "hidden" || e.videoRow(added) != "3" {
		t.Fatalf("the hidden post is %v, its video %s", p, e.videoRow(added))
	}
	version := e.item(fresh)["version"]
	for _, stopped := range []bool{true, false} {
		e.staffDo("admin", boss, "PUT", "/kols/"+k.id+"/stopped", map[string]bool{"stopped": stopped}, http.StatusNoContent)
		if got := e.queue(k); (got == "") != stopped {
			t.Fatalf("stopped %v: queue %q", stopped, got)
		}
		if stopped {
			e.desk("GET", "/queue/"+fresh, nil, http.StatusNotFound)
			e.desk("PUT", "/queue/"+fresh, map[string]any{"version": version, "grade": 3}, http.StatusNotFound)
		}
	}
	e.desk("PUT", "/queue/"+fresh, map[string]any{"version": version, "grade": 3}, http.StatusNoContent)
}

func TestRule_QueueSaysWhoLooks(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	a, b := e.newStaff("review"), e.newStaff("review")
	var f []string
	for range 3 {
		folder, _ := e.sent(k, "f")
		f = append(f, folder)
	}
	by := func(s staffAccount, at string) string {
		t.Helper()
		var out []string
		looks := map[string]any{}
		for _, it := range e.staffDo("review", s, "GET", "/queue?at="+at, nil, http.StatusOK)["items"].([]any) {
			looks[it.(map[string]any)["id"].(string)] = it.(map[string]any)["by"]
		}
		for _, folder := range f {
			out = append(out, fmt.Sprint(looks[folder]))
		}
		return strings.Join(out, " ")
	}
	const none = "<nil> <nil> <nil>"
	if got := by(a, f[0]+","+f[1]); got != none {
		t.Fatalf("a sees %s", got)
	}
	if got, want := by(b, f[2]), a.name+" "+a.name+" <nil>"; got != want {
		t.Fatalf("b sees %s, want %s", got, want)
	}
	by(b, "")                                                         // from another tab, which has nothing to say about the desk
	if got, want := by(a, f[1]), "<nil> <nil> "+b.name; got != want { // no longer at the first
		t.Fatalf("a sees %s, want %s", got, want)
	}
	// Both have the same one on the screen: it is that of who was first, whoever asks again, and then of the other.
	for range 2 {
		if got, want := by(b, f[1]), "<nil> "+a.name+" <nil>"; got != want {
			t.Fatalf("b, who came second, sees %s, want %s", got, want)
		}
	}
	if got := by(a, f[1]); got != none {
		t.Fatalf("a, who was first, sees %s", got)
	}
	by(a, f[0])
	by(b, f[1])
	if got, want := by(a, f[1]), "<nil> "+b.name+" <nil>"; got != want {
		t.Fatalf("a, who had left it, sees %s, want %s", got, want)
	}
	e.now = e.now.Add(20 * time.Second)
	by(b, f[1])
	e.now = e.now.Add(20 * time.Second)
	if got, want := by(a, ""), "<nil> "+b.name+" <nil>"; got != want {
		t.Fatalf("b says again that it is his, a sees %s, want %s", got, want)
	}
	by(b, "") // the other tab does not make it last longer
	e.now = e.now.Add(11 * time.Second)
	if got := by(a, ""); got != none {
		t.Fatalf("half a minute later a sees %s", got)
	}
	// It keeps nobody out.
	by(a, f[0])
	e.staffDo("review", b, "PUT", "/queue/"+f[0], e.verdict(f[0], 3, nil), http.StatusNoContent)
}

// AC128: how many verdicts the desk gave today, in Beijing, of each grade, by everybody.
func TestAC128_TodayFigures(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	today := func(at time.Time) (out [4]float64) {
		t.Helper()
		e.now = at
		for i, n := range e.desk("GET", "/queue", nil, http.StatusOK)["today"].([]any) {
			out[i] = n.(float64)
		}
		return out
	}
	midnight := time.Date(2026, 12, 27, 16, 0, 0, 0, time.UTC)
	evening, tomorrow := midnight.Add(24*time.Hour-time.Second), midnight.Add(24*time.Hour)
	others, othersTomorrow := today(evening), today(tomorrow) // the clock of other tests may be later
	expect := func(when string, want ...float64) {
		t.Helper()
		got, now := today(evening), midnight.Add(time.Hour)
		for i := range got {
			got[i] -= others[i]
		}
		if !slices.Equal(got[:], want) {
			t.Fatalf("%s: %v, want %v", when, got, want)
		}
		e.now = now
	}
	e.now = midnight.Add(-time.Minute)
	yesterday, _ := e.sent(k, "yesterday")
	f, v := e.sent(k, "f")
	g, _ := e.sent(k, "g")
	e.now = midnight.Add(-time.Second)
	e.judge(yesterday, 1)
	expect("a second before midnight", 0, 0, 0, 0)
	e.now = midnight
	e.judge(f, 0)
	expect("at midnight", 1, 0, 0, 0)
	e.send(k, f)
	e.judge(f, 1)
	expect("the same folder again", 1, 1, 0, 0)
	e.staffDo("review", e.newStaff("review"), "PUT", "/queue/"+g, e.verdict(g, 2, nil), http.StatusNoContent)
	expect("somebody else", 1, 1, 1, 0)
	e.edit(k, g, "x", 0, 0)
	e.send(k, g)
	e.judge(g, 3)
	e.addVideo(g, "v", 5)
	e.send(k, g)
	e.judge(g, 3)
	expect("an edit and a video", 1, 1, 1, 2)
	e.change(g, 1)
	e.change(g, 0)
	e.change(g, 2)
	e.judgeVideo(v, "x", http.StatusNoContent)
	e.judgeVideo(v, nil, http.StatusNoContent)
	e.change(f, 0)
	e.again(f, http.StatusNoContent)
	expect("what was changed later", 1, 1, 1, 2)
	if got := today(tomorrow); got != othersTomorrow {
		t.Fatalf("the next day %v, want %v", got, othersTomorrow)
	}
}

// AC99 and AC115: a verdict counts for what the reviewer saw. Whether it was sent in once or twice is no part of that.
func TestAC99_VerdictNeedsVersion(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	resend := func(f string, change func()) {
		e.cancel(k, f)
		change()
		e.send(k, f)
	}
	remove := func(v string) { e.kolDo(k, "DELETE", "/videos/"+v, nil, http.StatusNoContent) }
	for _, c := range []struct {
		name string
		do   func(f, first, fresh string) // first is what users see when it is online
		want int
	}{
		{"called back", func(f, _, _ string) { e.cancel(k, f) }, 409},
		{"called back, edited, sent in", func(f, _, _ string) { resend(f, func() { e.edit(k, f, "x", 0, 0) }) }, 409},
		{"called back, a video deleted, sent in", func(f, _, fresh string) { resend(f, func() { remove(fresh) }) }, 409},
		{"called back, a video added, sent in", func(f, _, _ string) { resend(f, func() { e.addVideo(f, "v", 5) }) }, 409},
		{"judged by somebody else", func(f, _, _ string) { e.judge(f, 0) }, 409},
		{"called back, deleted", func(f, _, _ string) { e.cancel(k, f); e.kolDo(k, "DELETE", "/posts/"+f, nil, http.StatusNoContent) }, 404},
		{"a video that users see deleted", func(_, first, _ string) { remove(first) }, 409},
		{"hidden from users", func(f, _, _ string) { e.hide(k, f, true) }, 409},
		{"turned down and put back", func(f, _, _ string) { e.judge(f, 0); e.again(f, 204) }, 409},
		{"called back, sent in as it was", func(f, _, _ string) { resend(f, func() {}) }, 204},
	} {
		for _, online := range []bool{false, true} {
			if online && c.want == 404 || !online && strings.Contains(c.name, "users") {
				continue
			}
			f := e.kolFolder(k, "f")
			first := e.addVideo(f, "v", 5)
			if online {
				e.send(k, f)
				e.judge(f, 3)
				e.edit(k, f, "edit", 0, 0) // so that there still is something to judge without the new video
			}
			fresh := e.addVideo(f, "v2", 5)
			e.send(k, f)
			body := e.verdict(f, 1, nil)
			e.now = e.now.Add(time.Minute)
			c.do(f, first, fresh)
			state := func() string {
				return e.text(`SELECT CONCAT(COALESCE((SELECT CONCAT(id, ':', status, ':', COALESCE(grade, '')) FROM posts WHERE folder_id = ?), ''), '/',
					COALESCE((SELECT GROUP_CONCAT(id, ':', status) FROM videos WHERE folder_id = ?), ''), '/', (SELECT COUNT(*) FROM verdicts WHERE folder_id = ?), '/',
					COALESCE((SELECT sent_at FROM folders WHERE id = ?), ''))`, f, f, f, f)
			}
			before := state()
			e.desk("PUT", "/queue/"+f, body, c.want)
			if after := state(); (after == before) != (c.want != 204) {
				t.Errorf("%s: %s became %s", c.name, before, after)
			}
			if c.want == 204 && e.post(k, f)["published_at"] != rfc(e.now) { // of the second click
				t.Errorf("%s: published at %v, want %s", c.name, e.post(k, f)["published_at"], rfc(e.now))
			}
		}
	}
	// The same for the verdicts given later.
	f, first := e.sent(k, "f")
	e.judge(f, 3)
	body := e.verdict(f, 1, nil)
	e.judgeVideo(first, "x", http.StatusNoContent)
	e.desk("PUT", "/folders/"+f+"/verdict", body, http.StatusConflict)
	e.judgeVideo(first, nil, http.StatusNoContent)
	v := e.addVideo(f, "v", 5)
	e.desk("PUT", "/folders/"+f+"/verdict", body, http.StatusConflict)
	remove(v)
	e.change(f, 0)
	e.desk("POST", "/folders/"+f+"/again", map[string]any{"version": body["version"]}, http.StatusConflict)
	e.desk("PUT", "/queue/"+f, e.verdict(f, 1, nil), http.StatusConflict) // nothing waits
	e.desk("PUT", "/folders/"+f+"/verdict", body, http.StatusConflict)    // nothing but the status is different
}

func TestRule_TwoReviewersOneVerdict(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	for range 10 {
		f, _ := e.sent(k, "f")
		var wg sync.WaitGroup
		var codes [2]int
		for i := range codes {
			s, body := e.newStaff("review"), e.verdict(f, []int{0, 3}[i], nil)
			wg.Go(func() {
				codes[i], _ = e.do(call{method: "PUT", path: "/api/v1/review/queue/" + f, token: s.token, body: body})
			})
		}
		wg.Wait()
		if codes[0]+codes[1] != http.StatusNoContent+http.StatusConflict || e.verdictRows(f) != "1" {
			t.Fatalf("codes %v, %s verdicts", codes, e.verdictRows(f))
		}
	}
}

// AC101: what is different from the last time somebody judged the folder.
func TestAC101_ItemShowsChanges(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	f := e.kolFolder(k, "f")
	a, b := e.addVideo(f, "a", 5), e.addVideo(f, "b", 5)
	e.send(k, f)
	changes := func(it map[string]any) string {
		var out []string
		for _, v := range it["videos"].([]any) {
			v := v.(map[string]any)
			out = append(out, fmt.Sprint(v["title"], v["status"], ":", v["change"]))
		}
		return strings.Join(out, " ") + fmt.Sprint(" gone", it["videos_gone"])
	}
	it := e.item(f)
	if it["kind"] != "new" || it["text"] != "text" || it["text_before"] != nil || it["rejected"] != nil || it["live"] != nil || changes(it) != "a5:<nil> b5:<nil> gone[]" {
		t.Fatalf("the first time: %v", it)
	}
	e.judge(f, 3)
	it = e.item(f)
	if it["kind"] != nil || it["waiting_since"] != nil || it["live"].(map[string]any)["grade"] != 3.0 || changes(it) != "a3:same b3:same gone[]" {
		t.Fatalf("nothing waits: %v", it)
	}
	e.change(f, 0)
	if r := e.item(f)["rejected"].(map[string]any); r["reason"] != "画质差" {
		t.Fatalf("taken down: %v", r)
	}
	e.change(f, 3)
	if r := e.item(f)["rejected"]; r != nil {
		t.Fatalf("put back: %v", r)
	}
	e.kolDo(k, "DELETE", "/videos/"+b, nil, http.StatusNoContent)
	c := e.addVideo(f, "c", 5)
	failed := e.addVideo(f, "failed", 4) // which reviewers are not told
	e.edit(k, f, "new words", 0, 0)
	if it = e.item(f); it["text"] != "text" || it["text_before"] != nil {
		t.Fatalf("not sent in: %v", it)
	}
	e.send(k, f)
	it = e.item(f)
	if it["kind"] != "edit" || it["text"] != "new words" || it["text_before"] != "text" || changes(it) != "a3:same c5:new gone[b]" {
		t.Fatalf("edited: %v", it)
	}
	e.kolDo(k, "PUT", "/folders/"+f+"/video-order", map[string][]string{"video_ids": {failed, c, a}}, http.StatusNoContent)
	if got := changes(e.item(f)); got != "c5:new a3:same gone[b]" {
		t.Fatalf("in another order: %s", got)
	}
	e.judge(f, 0) // the edit, and c on its own was all right
	if got := changes(e.item(f)); got != "c5:same a3:same gone[]" {
		t.Fatalf("the edit turned down: %s", got)
	}
	e.send(k, f)
	e.judge(f, 3)
	e.change(f, 0)
	e.send(k, f)
	e.judge(f, 0)
	e.kolDo(k, "PATCH", "/videos/"+a, map[string]string{"title": "renamed"}, http.StatusOK)
	it = e.item(f)
	if r := it["rejected"].(map[string]any); r["reason"] != "画质差" || it["again"] != true || it["text_before"] != nil || changes(it) != "c5:same renamed5:same gone[]" {
		t.Fatalf("turned down: %v", it)
	}
}

// The files of a picture have a new name in every version; what is in them tells whether a reviewer has seen it.
func TestRule_ChangedPictures(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	k := we.newKol()
	f := we.livePost(k, 1, 3)
	pictures := func() string {
		t.Helper()
		it := we.item(f)
		var out []string
		for _, p := range it["pictures"].([]any) {
			out = append(out, fmt.Sprint(p.(map[string]any)["change"]))
			for _, size := range []string{"url", "small_url"} {
				if we.picture(p.(map[string]any)[size]) == nil {
					t.Fatalf("no file at %v", p)
				}
			}
		}
		return strings.Join(out, " ") + fmt.Sprint(" gone ", it["pictures_gone"])
	}
	if got := pictures(); got != "same same same gone 0" {
		t.Fatalf("unchanged: %s", got)
	}
	_, tokens := we.edit(k, f, "", 1, 3, 0, 2)
	we.uploadAll(tokens, png, "")
	if got := pictures(); got != "same same same gone 0" {
		t.Fatalf("not sent in: %s", got)
	}
	we.send(k, f)
	if got := pictures(); got != "same same new gone 1" {
		t.Fatalf("edited: %s", got)
	}

	// A picture sent once more ends after the last one has completed the post and a reviewer has it before him.
	post, tokens := we.kolPost(k, "g", "", 1, 2)
	g := post["id"].(string)
	we.addVideo(g, "v", 5)
	we.uploadAll(tokens[:1], png, "")
	var body map[string]any
	we.static.OnPut = func(string) {
		we.static.OnPut = nil
		we.uploadAll(tokens[1:], png, "")
		we.send(k, g)
		body = we.verdict(g, 3, nil)
	}
	we.uploadAll(tokens[:1], makeImage(t, "other.png", 30, 20), "")
	we.desk("PUT", "/queue/"+g, body, http.StatusConflict)
	we.judge(g, 3)
}

// AC102: the verdicts so far, and what can still be done about each.
func TestAC102_History(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	word := fmt.Sprint("w", k.id, "%") // which is no wildcard in a search
	post, _ := e.kolPost(k, "folder "+word, "text "+word+" in it", 0, 0)
	f := post["id"].(string)
	e.addVideo(f, "v", 5)
	e.send(k, f)
	e.judge(f, 0)
	e.edit(k, f, "other words", 0, 0)
	e.send(k, f)
	e.judge(f, 1)
	find := func(query string) string {
		t.Helper()
		var out []string
		for _, v := range e.desk("GET", "/verdicts?"+query, nil, http.StatusOK)["items"].([]any) {
			v := v.(map[string]any)
			out = append(out, fmt.Sprintf("%v%v%v", v["kind"], v["grade"], v["reason"]))
			if v["folder_id"] != f || v["by"] != e.reviewer.name || v["kol"] != "KOL "+k.account || v["folder"] != "folder "+word {
				t.Fatalf("%v", v)
			}
		}
		return strings.Join(out, " ")
	}
	both := "again1<nil> new0画质差"
	for query, want := range map[string]string{
		"q=" + k.account: both, "q=folder+w" + k.id + "%25": both, "q=" + e.reviewer.name: both, "q=other+words&grade=1": "again1<nil>",
		"q=folder%25" + k.id: "", "q=text+w" + k.id: "new0画质差", "q=" + k.account + "&grade=0": "new0画质差", "q=" + k.account + "&grade=2": "", "q=" + k.account + "&limit=1": "again1<nil>",
	} {
		if got := find(query); got != want {
			t.Errorf("%s: %q, want %q", query, got, want)
		}
	}
	for _, bad := range []string{"grade=4", "grade=x", "cursor=!!", "limit=0"} {
		e.desk("GET", "/verdicts?"+bad, nil, http.StatusBadRequest)
	}
	e.change(f, 2)
	e.change(f, 0)
	e.again(f, http.StatusNoContent)
	if got := find("q=" + k.account); got != "change0画质差 change2<nil> "+both {
		t.Fatalf("history %q", got)
	}
	var paged []string
	for cursor := any(""); cursor != nil && len(paged) < 9; {
		query := fmt.Sprintf("q=%s&limit=1&cursor=%v", k.account, cursor)
		if cursor == "" {
			query = "q=" + k.account + "&limit=1"
		}
		paged = append(paged, find(query))
		cursor = e.desk("GET", "/verdicts?"+query, nil, http.StatusOK)["next_cursor"]
	}
	if got := strings.Join(paged, " "); got != "change0画质差 change2<nil> "+both {
		t.Fatalf("page by page %q", got)
	}
	if got := e.queue(k); got != f+":again" {
		t.Fatalf("queue %q", got)
	}
	e.desk("GET", "/folders/999999999", nil, http.StatusNotFound)
	e.desk("GET", "/folders/x", nil, http.StatusNotFound)
}

// AC103: reviewers play what they have to judge without saving it or paying for it, and only they do.
func TestAC103_ReviewHls(t *testing.T) {
	e := newEnv(t)
	u, v := e.savedVideo(3)
	e.desk("GET", "/queue", nil, http.StatusOK)
	get := func(path, token string) (int, string, http.Header) {
		w := e.raw(call{method: "GET", path: path, token: token})
		return w.Code, w.Body.String(), w.Header()
	}
	list := "/api/v1/review/hls/" + v + ".m3u8"
	for _, status := range []int{3, 5, 6} {
		e.exec(`UPDATE videos SET status = ? WHERE id = ?`, status, v)
		st, body, head := get(list, e.reviewer.token)
		segs := segmentsOf(body)
		if st != http.StatusOK || head.Get("Content-Type") != "application/vnd.apple.mpegurl" || head.Get("Cache-Control") != "no-store" || len(segs) != 3 {
			t.Fatalf("status %d: m3u8 = %d %v %s", status, st, head, body)
		}
		for n, seg := range segs {
			if want := media.SegmentURL(videoHost, "cdnkey", e.parseUint(v), n, e.now.Add(6*time.Hour)); seg != want {
				t.Fatalf("segment %s, want %s", seg, want)
			}
		}
		key := keyURLOf(t, body)
		if key != "https://"+reviewHost+"/api/v1/review/hls/"+v+".key" {
			t.Fatalf("key at %s", key)
		}
		if st, body, _ := get("/api/v1/review/hls/"+v+".key", e.reviewer.token); st != http.StatusOK || body != string(testHLSKey) {
			t.Fatalf("status %d: key = %d %q", status, st, body)
		}
		if st, _ := e.play(u.token, v); (st == http.StatusOK) != (status == 3) {
			t.Fatalf("status %d: a saver plays it: %d", status, st)
		}
	}
	for _, path := range []string{list, "/api/v1/review/hls/" + v + ".key"} {
		for _, token := range []string{"", u.token, e.newKol().token} {
			if st, _, _ := get(path, token); st != http.StatusUnauthorized {
				t.Fatalf("%s with the token %q = %d", path, token, st)
			}
		}
	}
	e.exec(`UPDATE videos SET status = 2 WHERE id = ?`, v)
	for _, name := range []string{v + ".m3u8", v + ".key", v, v + ".ts", "x.m3u8", "999999999.m3u8"} {
		if st, _, _ := get("/api/v1/review/hls/"+name, e.reviewer.token); st != http.StatusNotFound {
			t.Fatalf("%s = %d", name, st)
		}
	}
}

// AC104: users and KOLs never learn that there are grades. One of them has a badge that users see; its KOL is not told.
func TestAC104_GradeNeverLeaves(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser()
	token := e.discoverToken(u)
	e.follow("PUT", k.id, token)
	for grade := range 4 {
		f, v := e.sent(k, "f")
		e.judge(f, grade)
		e.save(u.token, f)
		saved := map[string]any{"from": e.post(k, f)["version"], "text": "x", "media_type": 0, "keep": []int{}}
		for _, c := range []call{
			{host: findHost, path: "/api/v1/feed"}, {host: findHost, path: "/api/v1/feed?kol_id=" + k.id}, {host: findHost, path: "/api/v1/feed?following=1", token: token},
			{host: findHost, path: "/api/v1/kols/" + k.id}, {host: findHost, path: "/api/v1/follows", token: token},
			{path: "/api/v1/saves", token: u.token}, {path: "/api/v1/folders/" + f, token: u.token}, {path: "/api/v1/saves/" + f + "/videos", token: u.token},
			{path: "/api/v1/kol/me", token: k.token}, {path: "/api/v1/kol/posts/" + f, token: k.token}, {path: "/api/v1/kol/posts/counts", token: k.token},
			{path: "/api/v1/kol/posts?list=published", token: k.token}, {path: "/api/v1/kol/posts?list=rejected", token: k.token},
			{path: "/api/v1/kol/folders/" + f + "/videos", token: k.token},
			{method: "PUT", path: "/api/v1/kol/posts/" + f + "/pinned", token: k.token, body: map[string]bool{"pinned": true}},
			{method: "PUT", path: "/api/v1/kol/posts/" + f, token: k.token, body: saved},
			{method: "PATCH", path: "/api/v1/kol/videos/" + v, token: k.token, body: map[string]string{"title": "x"}},
		} {
			if c.method == "" {
				c.method = "GET"
			}
			w := e.raw(c)
			if w.Code >= 400 && !(grade == 0 && strings.Contains(c.path, "/"+f) && c.token == u.token) {
				t.Fatalf("%s = %d %s", c.path, w.Code, w.Body)
			}
			body := w.Body.String()
			if strings.Contains(body, "grade") || strings.Contains(body, "rank") || c.host != findHost && strings.Contains(body, "badge") {
				t.Fatalf("%s tells: %s", c.path, body)
			}
		}
	}
}

// AC127: the highest grade has a badge wherever users see the post, and the other two look the same.
func TestAC127_Badge(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	token := e.discoverToken(e.createUser())
	e.follow("PUT", k.id, token)
	e.exec(`UPDATE posts SET status = 6 WHERE status = 5`) // what other tests leave behind
	var f [3]string
	for i := range f {
		f[i], _ = e.sent(k, "f")
		e.judge(f[i], i+1)
	}
	expect := func(when, want string) {
		t.Helper()
		for _, query := range []string{"", "&following=1", "&kol_id=" + k.id} {
			_, out := e.do(call{host: findHost, method: "GET", path: "/api/v1/feed?limit=3" + query, token: token})
			badges := map[string]any{}
			for _, p := range out["items"].([]any) {
				p := p.(map[string]any)
				badge, there := p["badge"]
				if !there {
					t.Fatalf("%v has no badge at all", p)
				}
				badges[p["folder"].(map[string]any)["id"].(string)] = badge
			}
			if got := fmt.Sprint(badges[f[0]], " ", badges[f[1]], " ", badges[f[2]]); len(badges) != 3 || got != want {
				t.Fatalf("%s, %q: %s of %v, want %s", when, query, got, badges, want)
			}
		}
	}
	expect("judged", "top <nil> <nil>")
	e.change(f[0], 3)
	expect("another grade", "<nil> <nil> <nil>")
	e.change(f[0], 1)
	expect("and the old one", "top <nil> <nil>")
	for i, grade := range []int{2, 1} { // an edit is judged anew
		e.edit(k, f[i], "x", 0, 0)
		e.send(k, f[i])
		e.judge(f[i], grade)
	}
	expect("edited", "<nil> top <nil>")
}

// AC108: a dot for a video that is new to the followers, in a new post or an old one.
func TestAC108_FollowDot(t *testing.T) {
	e := newEnv(t)
	k, quiet, u := e.newKol(), e.newKol(), e.createUser()
	token := e.discoverToken(u)
	old := e.published(k)
	for _, k := range []kolAccount{quiet, k} {
		e.now = e.now.Add(time.Minute)
		if st, out := e.follow("PUT", k.id, token); st != http.StatusNoContent {
			t.Fatalf("follow = %d %v", st, out)
		}
	}
	dots := func() string {
		t.Helper()
		st, out := e.do(call{host: findHost, method: "GET", path: "/api/v1/follows", token: token})
		if st != http.StatusOK {
			t.Fatalf("follows = %d %v", st, out)
		}
		var got []string
		for _, f := range out["items"].([]any) {
			f := f.(map[string]any)
			name := map[any]string{k.id: "k", quiet.id: "quiet"}[f["id"]]
			got = append(got, fmt.Sprint(name, ":", f["has_new"]))
		}
		return strings.Join(got, " ")
	}
	const none = "k:false quiet:false"
	expect := func(when, want string) {
		t.Helper()
		if got := dots(); got != want {
			t.Fatalf("%s: %s, want %s", when, got, want)
		}
	}
	later := func() { e.now = e.now.Add(time.Minute) }
	expect("just followed", none)
	later()
	e.edit(k, old, "x", 0, 0)
	e.pass(k, old)
	expect("edited", none)
	e.change(old, 0)
	e.change(old, 3)
	expect("taken down and put back", none)
	e.change(old, 0)
	e.pass(k, old)
	expect("taken down and passed again", none)
	added := e.addVideo(old, "v", 5)
	expect("a video added", none)
	e.pass(k, old)
	expect("and passed", "k:true quiet:false")
	e.judgeVideo(added, "x", http.StatusNoContent)
	expect("and turned down", none)
	e.judgeVideo(added, nil, http.StatusNoContent)
	expect("and let through again", "k:true quiet:false")
	e.kolDo(k, "DELETE", "/videos/"+added, nil, http.StatusNoContent)
	expect("and deleted", none)

	later()
	f, _ := e.sent(quiet, "f")
	expect("sent in", none)
	e.judge(f, 3)
	expect("passed", "k:false quiet:true")
	e.hide(quiet, f, true)
	expect("hidden", none)
	e.hide(quiet, f, false)
	later()
	e.kolPage(quiet.id, "") // somebody else looks
	stranger := e.createUser()
	e.kolPage(quiet.id, e.discoverToken(stranger))
	if n := e.text(`SELECT COUNT(*) FROM follows WHERE user_id = ?`, stranger.id); n != "0" {
		t.Fatal("looking made a follower")
	}
	expect("others looked", "k:false quiet:true")
	e.kolPage(quiet.id, token)
	expect("looked", none)
	later()
	g, _ := e.sent(quiet, "g")
	e.judge(g, 0)
	expect("turned down", none)
	e.edit(quiet, g, "better", 0, 0)
	e.pass(quiet, g)
	expect("passed the second time", "k:false quiet:true")

	// What counts is when it passed: the publish time is from before the visit.
	h, _ := e.sent(quiet, "h")
	later()
	e.kolPage(quiet.id, token)
	expect("looked while it waited", none)
	later()
	e.judge(h, 3)
	expect("passed after the visit", "k:false quiet:true")
	e.kolPage(quiet.id, token)
	later()
	i, _ := e.sent(quiet, "i")
	e.judge(i, 0)
	e.change(i, 3)
	expect("turned down by mistake and put online", "k:false quiet:true")
}

// AC88: stopping a KOL with his posts leaves none before the users, however it meets a verdict.
func TestAC88_StopKolAndVerdict(t *testing.T) {
	e := newEnv(t)
	boss := e.newStaff("admin")
	stop := func(k kolAccount, stopped, hide bool) {
		t.Helper()
		e.staffDo("admin", boss, "PUT", "/kols/"+k.id+"/stopped", map[string]bool{"stopped": stopped, "hide_posts": hide}, http.StatusNoContent)
	}
	statuses := func(k kolAccount) string {
		t.Helper()
		return e.text(`SELECT GROUP_CONCAT(status ORDER BY id) FROM posts WHERE kol_id = ?`, k.id)
	}
	for range 10 {
		k := e.newKol()
		f, _ := e.sent(k, "f")
		body := e.verdict(f, 3, nil)
		var wg sync.WaitGroup
		wg.Go(func() { stop(k, true, true) })
		var st int
		wg.Go(func() {
			st, _ = e.do(call{method: "PUT", path: "/api/v1/review/queue/" + f, token: e.reviewer.token, body: body})
		})
		wg.Wait()
		if got, want := statuses(k), map[int]string{http.StatusNoContent: "8", http.StatusNotFound: "4"}[st]; got != want {
			t.Fatalf("verdict %d: post %s, want %s", st, got, want)
		}
	}

	k, u := e.newKol(), e.createUser()
	shown := e.published(k)
	hidden, _ := e.sent(k, "hidden")
	e.judge(hidden, 3)
	e.hide(k, hidden, true)
	v := e.addPlayableVideo(shown, 1)
	e.setExpiry(u.id, e.now.Add(24*time.Hour))
	e.save(u.token, shown)
	watches := func(when string) {
		t.Helper()
		if s := e.list(u.token, "/api/v1/saves"); ids(s, "folder_id") != shown || s[0]["video_count"] != 1.0 {
			t.Fatalf("%s: a saver has %v", when, s)
		}
		e.playURL(u.token, v)
	}
	stop(k, true, false)
	if got := statuses(k); got != "5,6" {
		t.Fatalf("stopped, posts shown: %s", got)
	}
	watches("stopped, posts shown")
	stop(k, false, false)
	stop(k, true, true)
	if got := statuses(k); got != "8,6" || e.feedIDs("?kol_id="+k.id) != "" {
		t.Fatalf("stopped, posts hidden: %s", got)
	}
	watches("stopped, posts hidden")
	if it := e.item(shown); it["hidden"] != "stopped" || e.item(hidden)["hidden"] != "kol" {
		t.Fatalf("the desk sees %v", it)
	}
	e.change(shown, 1)
	if got := statuses(k); got != "8,6" || e.text(`SELECT grade FROM posts WHERE id = ?`, e.postOf(shown)) != "1" {
		t.Fatalf("grade changed: %s", got)
	}
	// The reviewers can still turn down a video and take that back, and put back what was turned down.
	e.judgeVideo(v, "x", http.StatusNoContent)
	e.judgeVideo(v, nil, http.StatusNoContent)
	watches("one video judged")
	e.change(hidden, 0)
	e.again(hidden, http.StatusNoContent)
	if got := e.queue(k); got != "" {
		t.Fatalf("a stopped KOL's %s waits", got)
	}
	stop(k, false, false)
	if got := statuses(k); got != "5,7" || e.feedIDs("?kol_id="+k.id) != shown || e.queue(k) != hidden+":again" {
		t.Fatalf("back: %s, queue %s", got, e.queue(k))
	}
}
