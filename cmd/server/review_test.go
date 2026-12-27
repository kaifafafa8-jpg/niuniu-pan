package main

import (
	"database/sql/driver"
	"encoding/base64"
	"fmt"
	"net/http"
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

func (e *env) deletePost(k kolAccount, folderID string) {
	e.t.Helper()
	e.kolDo(k, "DELETE", "/posts/"+e.postOf(folderID), nil, http.StatusNoContent)
}

// repost deletes the folder's post and sends in another.
func (e *env) repost(k kolAccount, folderID string) {
	e.t.Helper()
	e.deletePost(k, folderID)
	e.kolPost(k, folderID, "once more", 0, 0)
}

func (e *env) verdictRows(folderID string) string {
	e.t.Helper()
	return e.text(`SELECT COUNT(*) FROM verdicts WHERE folder_id = ?`, folderID)
}

// AC89: nobody but a reviewer brings anything before the users: not a finished post, not a finished video.
func TestAC89_OnlyVerdictPublishes(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser()
	e.setExpiry(u.id, e.now.Add(24*time.Hour))
	f := e.kolFolder(k, "f")
	v := e.addPlayableVideo(f, 1)
	e.exec(`UPDATE videos SET status = 5, ready_at = NULL WHERE id = ?`, v)
	e.kolPost(k, f, "text", 0, 0)
	if got := e.feedIDs("?kol_id=" + k.id); got != "" {
		t.Fatalf("feed shows %s", got)
	}
	st, out := e.do(call{method: "GET", path: "/api/v1/folders/" + f, token: u.token})
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	st, out = e.save(u.token, f)
	expectErr(t, st, out, http.StatusConflict, "NOT_SAVABLE")
	st, out = e.play(u.token, v)
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	if p := e.kolPostByFolder(k, f); p["status"] != 4.0 || p["reason"] != nil {
		t.Fatalf("the KOL sees %v, want it waiting", p)
	}
	if got := e.queue(k); got != f+":new" {
		t.Fatalf("queue %q", got)
	}
	e.pass(f)
	if got := e.feedIDs("?kol_id=" + k.id); got != e.postOf(f) {
		t.Fatalf("feed shows %q after the verdict", got)
	}
	st, out = e.save(u.token, f)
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
	f := e.kolFolder(k, "f")
	v := e.addVideo(f, "v", 5)
	e.kolPost(k, f, "text", 0, 0)
	body := e.verdict(f, 0, nil)
	for _, reason := range []any{nil, "", "  ", strings.Repeat("字", 51)} {
		body["reason"] = reason
		out := e.desk("PUT", "/queue/"+f, body, http.StatusBadRequest)
		if out["error"].(map[string]any)["field"] != "reason" {
			t.Fatalf("reason %v: %v", reason, out)
		}
	}
	for _, grade := range []any{nil, -1, 5} {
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
	if p := e.kolPostByFolder(k, f); p["status"] != 7.0 || p["reason"] != reason || p["published_at"] != nil {
		t.Fatalf("the KOL sees %v", p)
	}
	if got := e.videoRow(v); got != "5" || e.queue(k) != "" {
		t.Fatalf("video %s, queue %q: it waits with the post, for nobody", got, e.queue(k))
	}
	e.now = e.now.Add(time.Minute)
	e.edit(k, e.postOf(f), "better", 0, 0)
	if p := e.kolPostByFolder(k, f); p["status"] != 4.0 || p["reason"] != nil || p["text"] != "better" {
		t.Fatalf("after the edit the KOL sees %v", p)
	}
	if got := e.queue(k); got != f+":again" {
		t.Fatalf("queue %q", got)
	}
	it := e.item(f)
	r, _ := it["rejected"].(map[string]any)
	if r["reason"] != reason || r["by"] != e.reviewer.name || r["at"] != rfc(judged) || it["again"] != false || it["status"] != 4.0 {
		t.Fatalf("%v", it)
	}
	e.pass(f)
	if it := e.item(f); it["rejected"] != nil || e.kolPostByFolder(k, f)["status"] != 5.0 {
		t.Fatalf("after it passed: %v", it)
	}
}

// AC91: an edit turned down changes nothing for the users.
func TestAC91_RejectedEditKeepsOld(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	k := we.newKol()
	f := we.kolFolder(k, "f")
	id := we.livePost(k, f, 1, 2)
	before := we.kolPostByFolder(k, f)
	feed := func() any {
		t.Helper()
		_, out := we.do(call{host: findHost, method: "GET", path: "/api/v1/feed?kol_id=" + k.id})
		return fmt.Sprint(out["items"])
	}
	seen := feed()
	_, tokens := we.edit(k, id, "worse", 1, 2, 0)
	we.uploadAll(tokens, png, "")
	edit := we.editRow(id)
	v := we.addVideo(f, "sent in with it", 5)
	if got := we.queue(k); got != f+":edit" {
		t.Fatalf("queue %q", got)
	}
	we.judge(f, 0)
	before["reason"] = "画质差"
	refused := func() {
		t.Helper()
		we.expectUntouched(k, f, before, 7.0)
		if feed() != seen {
			t.Fatalf("users see %v, before the edit %v", feed(), seen)
		}
		we.media(we.kolPostByFolder(k, f))
	}
	refused()
	if got := we.videoRow(v); got != "6画质差" {
		t.Fatalf("the video is %s", got)
	}

	// Judged wrong: once more. The video has to be let through by itself.
	again := func(want int) {
		t.Helper()
		we.desk("POST", "/folders/"+f+"/again", map[string]any{"version": we.item(f)["version"]}, want)
	}
	if it := we.item(f); it["again"] != true || it["status"] != 5.0 {
		t.Fatalf("%v", it)
	}
	again(http.StatusNoContent)
	if p := we.kolPostByFolder(k, f); we.queue(k) != f+":edit" || we.videoRow(v) != "6画质差" || p["edit_status"] != 4.0 || p["reason"] != nil {
		t.Fatalf("queue %q, video %s, the KOL sees %v", we.queue(k), we.videoRow(v), p)
	}
	again(http.StatusConflict)
	we.judge(f, 0)
	refused()

	// Another edit takes the place of the one that was turned down.
	we.edit(k, id, "better", 1, 2, 0, 1)
	we.waitNoFiles(we.postPrefix(edit))
	if n := we.rows(`edit_of = ?`, id); n != 1 {
		t.Fatalf("%d edit rows", n)
	}
	we.desk("PUT", "/queue/"+f, we.verdict(f, 3, map[string]any{v: nil}), http.StatusNoContent)
	if p := we.kolPostByFolder(k, f); p["text"] != "better" || p["status"] != 5.0 || p["edit_status"] != nil || p["reason"] != nil || we.videoRow(v) != "3" {
		t.Fatalf("passed: %v, video %s", p, we.videoRow(v))
	}

	// A post that was taken down cannot wait for the desk once its KOL has begun a newer version, whatever becomes of that.
	// It can be put online: a takedown by mistake must not last until the KOL is done.
	id = we.postOf(f)
	_, tokens = we.edit(k, id, "next", 1, 2, 0)
	we.change(f, 0)
	for _, status := range []int{2, 3, 1} {
		we.exec(`UPDATE posts SET status = ? WHERE edit_of = ?`, status, id)
		if it := we.item(f); it["again"] != false || it["kind"] != nil {
			t.Fatalf("with an edit in status %d: %v", status, it)
		}
		again(http.StatusConflict)
		we.change(f, 4)
		if p := we.kolPostByFolder(k, f); p["id"] != id || p["text"] != "better" || p["status"] != 5.0 || p["edit_status"] != float64(status) {
			t.Fatalf("online again: the KOL sees %v", p)
		}
		we.change(f, 0)
	}
	we.uploadAll(tokens, png, "")
	again(http.StatusConflict)

	// Once the new version waits it is what the reviewer is shown, so nothing here puts the old one online.
	we.desk("PUT", "/folders/"+f+"/verdict", we.verdict(f, 4, nil), http.StatusConflict)
	we.judge(f, 0)
	if p := we.kolPostByFolder(k, f); p["id"] == id || p["text"] != "next" || p["status"] != 7.0 || p["edit_status"] != nil || we.rows(`kol_id = ?`, k.id) != 1 {
		t.Fatalf("the KOL sees %v, %d rows", p, we.rows(`kol_id = ?`, k.id))
	}
	again(http.StatusNoContent)
	if p := we.kolPostByFolder(k, f); we.queue(k) != f+":again" || p["reason"] != nil {
		t.Fatalf("queue %q, the KOL sees %v", we.queue(k), p)
	}

	// A post taken down after its edit was turned down: the takedown was last. The edit cannot join it in the queue.
	we.judge(f, 4)
	id = we.postOf(f)
	we.edit(k, id, "last", 0, 0)
	we.judge(f, 0)
	we.change(f, 0)
	again(http.StatusNoContent)
	if got := we.text(`SELECT GROUP_CONCAT(status ORDER BY edit_of IS NOT NULL) FROM posts WHERE ? IN (id, edit_of)`, id); got != "4,7" || we.queue(k) != f+":again" {
		t.Fatalf("statuses %s, queue %q", got, we.queue(k))
	}
	if we.item(f)["again"] != false {
		t.Fatal("the edit is still offered")
	}
	again(http.StatusConflict)
}

// AC92: nobody sees a new video before it has passed; then its upload time is the post's.
func TestAC92_VideoAddedLater(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser()
	e.setExpiry(u.id, e.now.Add(24*time.Hour))
	id := e.published(k)
	f := e.folderOfPost(id)
	e.save(u.token, f)
	published := e.kolPostByFolder(k, f)["published_at"]
	e.now = e.now.Add(time.Hour)
	uploaded := e.now
	v := e.addVideo(f, "new", 5)
	e.now = e.now.Add(time.Hour)
	saved := func() map[string]any { t.Helper(); return e.list(u.token, "/api/v1/saves")[0] }
	if s := saved(); s["video_count"] != 0.0 || s["has_update"] != false || len(e.list(u.token, "/api/v1/saves/"+f+"/videos")) != 0 {
		t.Fatalf("a saver sees a video nobody has reviewed: %v", s)
	}
	st, out := e.play(u.token, v)
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	if p := e.kolPostByFolder(k, f); p["published_at"] != published || e.queue(k) != f+":videos" {
		t.Fatalf("published at %v, queue %q", p["published_at"], e.queue(k))
	}
	e.now = e.now.Add(time.Hour)
	e.judge(f, 2)
	if s := saved(); s["video_count"] != 1.0 || s["has_update"] != true {
		t.Fatalf("after it passed a saver sees %v", s)
	}
	if got := e.text(`SELECT grade FROM posts WHERE id = ?`, id); got != "2" { // of the post as it is now
		t.Fatalf("grade %s", got)
	}
	if p := e.kolPostByFolder(k, f); p["published_at"] != rfc(uploaded) || p["id"] != id {
		t.Fatalf("published at %v, want %s", p["published_at"], rfc(uploaded))
	}
}

// Every line of the table in "审核台的结论".
func TestRule_VideoStatesAfterVerdict(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	for _, c := range []struct {
		name   string
		online bool // before the verdict; if not, it is the post of a folder that was online once
		grade  int
		want   string // of a playable video, a waiting one, one turned down; then the same marked
	}{
		{"an online post passes", true, 3, "3 3 6old | 6own 6own 3"},
		{"new videos of an online post are turned down", true, 0, "3 6画质差 6old | 6own 6own 3"},
		{"a post passes", false, 3, "3 3 6old | 6own 6own 3"},
		{"a post is turned down", false, 0, "5 5 6old | 6own 6own 5"},
	} {
		f := e.folderOfPost(e.published(k))
		var v []string
		for range 2 {
			v = append(v, e.addVideo(f, "playable", 3), e.addVideo(f, "waiting", 5), e.addVideo(f, "refused", 6))
		}
		was := e.now
		e.exec(`UPDATE videos SET reason = 'old' WHERE folder_id = ? AND status = 6`, f)
		if !c.online {
			e.repost(k, f)
		}
		e.now = e.now.Add(time.Minute)
		e.desk("PUT", "/queue/"+f, e.verdict(f, c.grade, map[string]any{v[3]: "own", v[4]: " own ", v[5]: nil}), http.StatusNoContent)
		// Turning down what was added to it does nothing to a post that is online.
		if p := e.kolPostByFolder(k, f); c.online && (p["status"] != 5.0 || p["reason"] != nil || p["published_at"] == nil || !strings.Contains(e.feedIDs("?kol_id="+k.id), e.postOf(f))) {
			t.Errorf("%s: the post is %v", c.name, p)
		}
		var got [6]string
		for i := range v {
			got[i] = e.videoRow(v[i])
		}
		if s := strings.Join(got[:3], " ") + " | " + strings.Join(got[3:], " "); s != c.want {
			t.Errorf("%s: %s, want %s", c.name, s, c.want)
		}
		for i, want := range []any{was, e.now} { // once and for all: a video that comes back is not new
			at := e.text(`SELECT COALESCE(MAX(DATE_FORMAT(ready_at, '%Y-%m-%dT%H:%i:%sZ')), '') FROM videos WHERE id = ?`, v[i])
			if got[i] == "3" && at != rfc(want.(time.Time)) {
				t.Errorf("%s: video %d became playable at %s, want %s", c.name, i, at, rfc(want.(time.Time)))
			}
		}
	}
	// A video of another folder.
	f, other := e.folderOfPost(e.published(k)), e.folderOfPost(e.published(k))
	e.addVideo(f, "v", 5)
	for _, id := range []string{e.addVideo(other, "v", 5), "x"} {
		out := e.desk("PUT", "/queue/"+f, e.verdict(f, 3, map[string]any{id: "own"}), http.StatusBadRequest)
		if out["error"].(map[string]any)["field"] != "videos" {
			t.Fatalf("video %s: %v", id, out)
		}
	}
}

// AC93: one video, judged after the post.
func TestAC93_VideoVerdictNeedsLivePost(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser()
	f := e.kolFolder(k, "f")
	v := e.addVideo(f, "v", 5)
	e.judgeVideo(v, "x", http.StatusConflict) // no post
	e.kolPost(k, f, "t", 0, 0)
	e.judgeVideo(v, "x", http.StatusConflict) // it waits with its post
	e.pass(f)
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
	e.judgeVideo("999999999", "x", http.StatusNotFound)
	if out := e.desk("PUT", "/videos/"+v+"/verdict", map[string]any{"reason": " "}, http.StatusBadRequest); out["error"].(map[string]any)["field"] != "reason" {
		t.Fatalf("an empty reason: %v", out)
	}
}

// AC94: a no takes the whole folder from everybody, whatever the KOL has done with the post, until a post of it passes.
func TestAC94_TakedownHidesFolder(t *testing.T) {
	for _, c := range []struct {
		name string
		down func(e *env, k kolAccount, f string)
	}{
		{"online post", func(e *env, k kolAccount, f string) { e.change(f, 0) }},
		{"hidden post", func(e *env, k kolAccount, f string) {
			e.kolDo(k, "PUT", "/posts/"+e.postOf(f)+"/hidden", map[string]bool{"hidden": true}, http.StatusOK)
			e.change(f, 0)
		}},
		{"post sent in again", func(e *env, k kolAccount, f string) {
			e.repost(k, f)
			e.judge(f, 0)
		}},
		{"no post", func(e *env, k kolAccount, f string) {
			e.deletePost(k, f)
			e.change(f, 0)
		}},
		{"post not sent in yet", func(e *env, k kolAccount, f string) {
			e.deletePost(k, f)
			p, _ := e.kolPost(k, f, "", 1, 1)
			e.change(f, 0)
			if got := e.postStatus(p["id"].(string)); got != 1 {
				t.Fatalf("the unfinished post is %d", got)
			}
			// Only a no: there is no post that could have a grade.
			e.desk("PUT", "/folders/"+f+"/verdict", e.verdict(f, 3, nil), http.StatusConflict)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			k, u, other := e.newKol(), e.createUser(), e.createUser()
			e.setExpiry(u.id, e.now.Add(24*time.Hour))
			f := e.folderOfPost(e.published(k))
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

			c.down(e, k, f)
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
			gone("taken down")
			// A saver's own doings go on: he saves it again, unpins and pins it.
			if st, out := e.save(u.token, f); st != http.StatusNoContent {
				t.Fatalf("save again = %d %v", st, out)
			}
			e.exec(`UPDATE user_saves SET saved_at = saved_at - INTERVAL 1 HOUR WHERE folder_id = ?`, f)
			if e.rows(`folder_id = ?`, f) > 0 {
				e.deletePost(k, f)
			}
			e.now = e.now.Add(time.Minute)
			added := e.addVideo(f, "new", 5)
			gone("post deleted, video added")
			e.kolPost(k, f, "please", 0, 0)
			gone("sent in")
			if got := e.queue(k); got != f+":again" {
				t.Fatalf("queue %q", got)
			}
			// The new one is not what this is about, and would be an update.
			e.desk("PUT", "/queue/"+f, e.verdict(f, 4, map[string]any{added: "x"}), http.StatusNoContent)
			if got := saves(); got != second+","+f {
				t.Fatalf("after it passed a saver has %s, want %s,%s", got, second, f)
			}
			if s := e.list(u.token, "/api/v1/saves")[1]; s["pinned"] != true || s["has_update"] != false || s["video_count"] != 1.0 {
				t.Fatalf("it came back as %v", s)
			}
			e.playURL(u.token, v)
		})
	}
}

// A folder whose videos all wait for their first verdict is empty, but not gone.
func TestRule_FolderOfNewVideosStays(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser()
	f := e.folderOfPost(e.published(k))
	e.save(u.token, f)
	e.deletePost(k, f)
	e.desk("PUT", "/folders/"+f+"/verdict", e.verdict(f, 0, nil), http.StatusConflict) // nothing to take from anybody
	e.addVideo(f, "new", 5)
	if s := e.list(u.token, "/api/v1/saves"); len(s) != 1 || s[0]["video_count"] != 0.0 {
		t.Fatalf("saves = %v", s)
	}
	e.desk("PUT", "/folders/"+f+"/verdict", e.verdict(f, 0, nil), http.StatusConflict)
	// Nor is it gone when its post is taken down.
	g := e.folderOfPost(e.published(k))
	v := e.addPlayableVideo(g, 1)
	e.save(u.token, g)
	e.change(g, 0)
	if s := e.list(u.token, "/api/v1/saves"); ids(s, "folder_id") != f {
		t.Fatalf("taken down with its video: saves = %v", s)
	}
	e.kolDo(k, "DELETE", "/videos/"+v, nil, http.StatusNoContent)
	if s := e.list(u.token, "/api/v1/saves"); ids(s, "folder_id") != g+","+f || s[0]["video_count"] != 0.0 {
		t.Fatalf("taken down and empty: saves = %v", s)
	}
}

// AC95: the end of a takedown lets out what the reviewer had seen, at its old time.
func TestAC95_RestoreOnlySeenVideos(t *testing.T) {
	e := newEnv(t)
	k, u, boss := e.newKol(), e.createUser(), e.newStaff("admin")
	f := e.kolFolder(k, "f")
	seen := e.addVideo(f, "seen", 5)
	e.kolPost(k, f, "t", 0, 0)
	e.pass(f)
	e.now = e.now.Add(time.Minute)
	e.save(u.token, f)
	before := e.kolPostByFolder(k, f)
	ready := e.text(`SELECT ready_at FROM videos WHERE id = ?`, seen)
	e.now = e.now.Add(time.Hour)
	e.change(f, 0)
	added := e.addVideo(f, "added", 5)
	if p := e.kolPostByFolder(k, f); p["status"] != 7.0 || p["reason"] != "画质差" || p["published_at"] != nil {
		t.Fatalf("taken down: %v", p)
	}
	stop := func(stopped bool) {
		t.Helper()
		e.staffDo("admin", boss, "PUT", "/kols/"+k.id+"/stopped", map[string]bool{"stopped": stopped}, http.StatusNoContent)
	}
	stop(true)
	e.desk("PUT", "/folders/"+f+"/verdict", e.verdict(f, 2, nil), http.StatusConflict)
	stop(false)
	e.change(f, 2)
	e.exec(`UPDATE kols SET token_hash = UNHEX(SHA2(CONCAT('kol:', ?), 256)) WHERE id = ?`, k.token, k.id)
	if p := e.kolPostByFolder(k, f); p["status"] != 5.0 || p["reason"] != nil || p["published_at"] != before["published_at"] || e.item(f)["live"].(map[string]any)["grade"] != 2.0 {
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
	// What was turned down by mistake passes the same way.
	g := e.kolFolder(k, "g")
	v := e.addVideo(g, "v", 5)
	e.kolPost(k, g, "t", 0, 0)
	sent := e.now
	e.now = e.now.Add(time.Minute)
	e.judge(g, 0)
	e.change(g, 4)
	if p := e.kolPostByFolder(k, g); p["status"] != 5.0 || p["published_at"] != rfc(sent) || e.videoRow(v) != "3" {
		t.Fatalf("passed after all: %v, video %s", p, e.videoRow(v))
	}
}

// Only the newest version of a post that is not online is judged. The one before has no readers: it goes with the edit when
// that has nothing to upload, else with the verdict, because until then the files may fail to come.
func TestRule_EditOfflineJudgesNewest(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	k := we.newKol()
	f := we.kolFolder(k, "f")
	id := we.livePost(k, f, 1, 3)
	we.change(f, 0)
	for _, from := range []float64{7, 4} {
		if p := we.kolPostByFolder(k, f); p["status"] != from {
			t.Fatalf("status %v, want %v", p["status"], from)
		}
		n := len(we.kolPostByFolder(k, f)["image_urls"].([]any)) - 1
		p, _ := we.edit(k, id, "fewer", 1, n, []int{0, 1}[:n]...)
		if p["id"] == id || p["status"] != 4.0 || p["edit_status"] != nil || p["reason"] != nil || we.rows(`kol_id = ?`, k.id) != 1 {
			t.Fatalf("after the edit: %v, %d rows", p, we.rows(`kol_id = ?`, k.id))
		}
		we.waitNoFiles(we.postPrefix(id))
		id = p["id"].(string)
	}

	// With files to upload the old version stays, but nobody judges what the KOL no longer wants.
	kept := func(status, editStatus float64) {
		t.Helper()
		p := we.kolPostByFolder(k, f)
		if p["id"] != id || p["text"] != "fewer" || p["status"] != status || p["edit_status"] != editStatus || we.queue(k) != "" || we.item(f)["again"] != false {
			t.Fatalf("queue %q, the KOL sees %v", we.queue(k), p)
		}
		we.media(p)
	}
	verdict := we.verdict(f, 4, nil) // of a reviewer who has the old version before them
	p, _ := we.edit(k, id, "more", 1, 2, 0)
	if p["id"] != id || p["status"] != 4.0 || p["edit_status"] != 1.0 {
		t.Fatalf("the edit answers %v", p)
	}
	kept(4, 1)
	we.desk("PUT", "/queue/"+f, verdict, http.StatusConflict)
	we.desk("PUT", "/queue/"+f, we.verdict(f, 4, nil), http.StatusConflict)
	we.exec(`UPDATE posts SET status = 2 WHERE edit_of = ?`, id)
	kept(4, 2)
	// Its files never came, or were no good: the KOL edits once more.
	we.exec(`UPDATE posts SET status = 3 WHERE edit_of = ?`, id)
	kept(4, 3)
	for grade, status := range []float64{7, 5} {
		_, tokens := we.edit(k, id, "more", 1, 2, 0)
		we.uploadAll(tokens, png, "")
		if p := we.kolPostByFolder(k, f); p["id"] != id || p["edit_status"] != 4.0 || !strings.HasPrefix(we.queue(k), f+":") || we.item(f)["text"] != "more" {
			t.Fatalf("queue %q for %v, the KOL sees %v", we.queue(k), we.item(f), p)
		}
		we.judge(f, grade)
		p := we.kolPostByFolder(k, f)
		if p["id"] == id || p["text"] != "more" || p["status"] != status || p["edit_status"] != nil || (p["reason"] == nil) != (grade > 0) || we.rows(`kol_id = ?`, k.id) != 1 {
			t.Fatalf("grade %d: the KOL sees %v, %d rows", grade, p, we.rows(`kol_id = ?`, k.id))
		}
		we.waitNoFiles(we.postPrefix(id))
		we.media(p)
		id = p["id"].(string)
	}

	// It is let through after all while the edit is copying what it keeps: now there are readers.
	we.change(f, 0)
	we.static.PutErr = func(string) error {
		we.static.PutErr = nil
		we.change(f, 4)
		return nil
	}
	p, _ = we.edit(k, id, "late", 1, 1, 0)
	if p["id"] != id || p["status"] != 5.0 || p["edit_status"] != 4.0 || p["text"] != "more" || we.queue(k) != f+":edit" {
		t.Fatalf("the edit that came too late: %v, queue %q", p, we.queue(k))
	}
}

// AC97: the time of the newest video users can see, and not before the folder was first sent in and passed.
func TestAC97_PublishedAt(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	f := e.kolFolder(k, "f")
	// pass lets a post through that is not online. The desk has said what its time would be.
	pass := func() {
		t.Helper()
		told := e.item(f)["publish_at"]
		e.pass(f)
		if p := e.kolPostByFolder(k, f); told == nil || told != p["published_at"] || e.item(f)["publish_at"] != nil {
			t.Fatalf("published at %v, the desk said %v", p["published_at"], told)
		}
	}
	hour := func() time.Time { e.now = e.now.Add(time.Hour); return e.now }
	upload := func() (id string, at time.Time) { at = hour(); return e.addVideo(f, "v", 5), at }
	expect := func(when string, want time.Time) {
		t.Helper()
		hour()
		if p := e.kolPostByFolder(k, f); p["published_at"] != rfc(want) {
			t.Fatalf("%s: published at %v, want %s", when, p["published_at"], rfc(want))
		}
	}
	early, _ := upload()
	sent := hour()
	e.kolPost(k, f, "t", 0, 0)
	hour()
	pass()
	expect("first, with a video from before", sent)
	first, at1 := upload()
	e.pass(f)
	expect("a video added", at1)
	newest, at2 := upload()
	e.pass(f)
	expect("another", at2)
	e.edit(k, e.postOf(f), "new words", 0, 0)
	hour()
	e.pass(f)
	expect("edited", at2)
	for _, hidden := range []bool{true, false} {
		e.kolDo(k, "PUT", "/posts/"+e.postOf(f)+"/hidden", map[string]bool{"hidden": hidden}, http.StatusOK)
		expect("hidden and shown", at2)
	}
	e.judgeVideo(newest, "x", http.StatusNoContent)
	expect("the newest video turned down", at1)
	e.judgeVideo(newest, nil, http.StatusNoContent)
	expect("and let through", at2)
	e.kolDo(k, "DELETE", "/videos/"+early, nil, http.StatusNoContent)
	expect("an old video deleted", at2)
	e.kolDo(k, "DELETE", "/videos/"+newest, nil, http.StatusNoContent)
	expect("the newest deleted", at1)
	e.change(f, 0)
	hour()
	e.change(f, 1)
	expect("taken down and back", at1)
	e.repost(k, f)
	e.exec(`UPDATE videos SET status = 6 WHERE id = ?`, e.addVideo(f, "refused", 5))
	hour()
	pass()
	expect("posted again", at1)
	e.kolDo(k, "DELETE", "/videos/"+first, nil, http.StatusNoContent)
	expect("no video left", sent)

	// The first post to pass counts, not the first to be sent in; and a video that came after it.
	f = e.kolFolder(k, "g")
	e.kolPost(k, f, "t", 0, 0)
	e.judge(f, 0)
	sent = hour()
	e.edit(k, e.postOf(f), "t2", 0, 0)
	hour()
	pass()
	expect("passed the second time", sent)
	f = e.kolFolder(k, "h")
	e.kolPost(k, f, "t", 0, 0)
	_, at := upload()
	pass()
	expect("a video uploaded while the post waited", at)
}

// AC96: a grade is worth hours in 推荐 and nothing anywhere else. A page further on, a changed grade loses and repeats
// none of the others.
func TestAC96_RankFeedPaging(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	e.published(k)                         // older than all others, for the last page
	e.now = e.now.Add(60 * 24 * time.Hour) // later than what other tests leave behind
	bonus := []int{0, 48, 24, 12, 0}
	type entry struct{ id, folder string }
	at := map[int]entry{} // by rank, in hours from now
	for i, c := range []struct{ hour, grade int }{{0, 4}, {1, 1}, {2, 2}, {3, 3}, {5, 4}, {20, 4}, {26, 3}, {47, 4}} {
		start := e.now
		e.now = e.now.Add(time.Duration(c.hour) * time.Hour)
		f := e.kolFolder(k, fmt.Sprint(i))
		p, _ := e.kolPost(k, f, "t", 0, 0)
		e.judge(f, c.grade)
		at[c.hour+bonus[c.grade]] = entry{p["id"].(string), f}
		e.now = start
	}
	e.now = e.now.Add(100 * time.Hour)
	order := func(ranks ...int) string {
		var out []string
		for _, r := range ranks {
			out = append(out, at[r].id)
		}
		return strings.Join(out, ",")
	}
	want := order(49, 47, 38, 26, 20, 15, 5, 0)
	pages := func(path string, c call, key string, after1 func()) string {
		t.Helper()
		var got []string
		cursor := ""
		for page := range 4 {
			c.method, c.path = "GET", path+"limit=2"+cursor
			st, out := e.do(c)
			if st != http.StatusOK || len(out["items"].([]any)) != 2 {
				t.Fatalf("%s = %d %v", c.path, st, out)
			}
			for _, p := range out["items"].([]any) {
				got = append(got, p.(map[string]any)[key].(string))
			}
			cursor = fmt.Sprint("&cursor=", out["next_cursor"])
			if page == 0 && after1 != nil {
				after1()
			}
		}
		return strings.Join(got, ",")
	}
	feed := call{host: findHost}
	if got := pages("/api/v1/feed?", feed, "id", nil); got != want {
		t.Fatalf("feed %s, want %s", got, want)
	}
	e.desk("GET", "/queue", nil, http.StatusOK)
	var folders []string
	for _, r := range []int{49, 47, 38, 26, 20, 15, 5, 0} {
		folders = append(folders, at[r].folder)
	}
	if got := pages("/api/v1/review/live?", call{token: e.reviewer.token}, "id", nil); got != strings.Join(folders, ",") {
		t.Fatalf("live %s, want %v", got, folders)
	}
	u := e.createUser()
	token := e.discoverToken(u)
	e.follow("PUT", k.id, token)
	for _, query := range []string{"kol_id=" + k.id, "following=1"} {
		if got := pages("/api/v1/feed?"+query+"&", call{host: findHost, token: token}, "id", nil); got != order(47, 38, 20, 5, 15, 26, 49, 0) {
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
	inner, err := base64.RawURLEncoding.DecodeString(string(plain))
	if err != nil || strings.Contains(string(inner), at[49].id) || strings.Contains(string(plain), "|") {
		t.Fatalf("the cursor tells %q", plain)
	}
	for _, bad := range []string{base64.RawURLEncoding.EncodeToString([]byte("2030-01-01T00:00:00Z|1")), cursor[:len(cursor)-3] + "AAA", base64.RawURLEncoding.EncodeToString([]byte("AAAA"))} {
		st, out := e.do(call{host: findHost, method: "GET", path: "/api/v1/feed?cursor=" + bad})
		expectErr(t, st, out, http.StatusBadRequest, "INVALID_ARGUMENT")
	}
	// One of the last page becomes the first of all.
	got := pages("/api/v1/feed?", feed, "id", func() { e.change(at[5].folder, 1) })
	if !strings.HasPrefix(got, order(49, 47, 38, 26, 20, 15, 0)) {
		t.Fatalf("with a grade changed on the way: %s, want %s and then others", got, order(49, 47, 38, 26, 20, 15, 0))
	}
	if got := strings.Split(pages("/api/v1/feed?", feed, "id", nil), ",")[0]; got != at[5].id {
		t.Fatalf("the first is %s, want %s", got, at[5].id)
	}
}

// AC98: who waits, why, and in which order.
func TestAC98_QueueRules(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	next := func() { e.now = e.now.Add(time.Minute) }
	fresh := func(name string) string {
		next()
		f := e.kolFolder(k, name)
		e.kolPost(k, f, name, 0, 0)
		return f
	}
	passed := func(name string) string { f := fresh(name); e.pass(f); return f }

	edited, withVideo := passed("edited"), passed("video added")
	first := fresh("new")
	next()
	e.addVideo(withVideo, "v", 5) // counts from its upload, the oldest of them
	next()
	e.edit(k, e.postOf(edited), "x", 0, 0)
	next()
	e.addVideo(withVideo, "v2", 5)
	refused := fresh("refused")
	e.judge(refused, 0)
	next()
	e.edit(k, e.postOf(refused), "x", 0, 0)
	refusedAnew := fresh("refused, deleted, posted")
	e.judge(refusedAnew, 0)
	next()
	e.repost(k, refusedAnew)
	again := passed("deleted, posted")
	next()
	e.repost(k, again)
	editRefused := passed("edit refused, deleted, posted")
	e.edit(k, e.postOf(editRefused), "x", 0, 0)
	e.judge(editRefused, 0)
	next()
	e.repost(k, editRefused)
	down := passed("taken down, edited")
	e.change(down, 0)
	next()
	e.edit(k, e.postOf(down), "x", 0, 0)
	hidden := passed("hidden, video added")
	e.kolDo(k, "PUT", "/posts/"+e.postOf(hidden)+"/hidden", map[string]bool{"hidden": true}, http.StatusOK)
	next()
	added := e.addVideo(hidden, "v", 5)

	// Not in it: videos still being transcoded, a new version still being uploaded, a post that is not complete, nothing new.
	transcoding := fresh("transcoding")
	busy := e.addVideo(transcoding, "v", 2)
	uploading := passed("uploading")
	e.addVideo(uploading, "v", 5)
	e.edit(k, e.postOf(uploading), "x", 1, 1)
	e.kolPost(k, e.kolFolder(k, "incomplete"), "", 1, 1)
	passed("nothing new")
	unposted := e.kolFolder(k, "no post")
	e.addVideo(unposted, "v", 5)
	e.desk("GET", "/queue/"+unposted, nil, http.StatusNotFound)

	want := []string{first + ":new", withVideo + ":videos", edited + ":edit", refused + ":again", refusedAnew + ":again", again + ":repost",
		editRefused + ":repost", down + ":again", hidden + ":videos"}
	if got := e.queue(k); got != strings.Join(want, " ") {
		t.Fatalf("queue\n%s, want\n%s", got, strings.Join(want, " "))
	}
	e.exec(`UPDATE videos SET status = 5 WHERE id = ?`, busy)
	e.exec(`UPDATE posts SET status = 3 WHERE edit_of = ?`, e.postOf(uploading)) // failed, so the post itself counts again
	if got := e.queue(k); got != strings.Join(append(want, transcoding+":new", uploading+":videos"), " ") {
		t.Fatalf("queue %s", got)
	}
	// What was added to a hidden post does not bring it out.
	e.pass(hidden)
	if p := e.kolPostByFolder(k, hidden); p["status"] != 6.0 || e.videoRow(added) != "3" {
		t.Fatalf("the hidden post is %v, its video %s", p, e.videoRow(added))
	}
	boss := e.newStaff("admin")
	for _, stopped := range []bool{true, false} {
		version := e.item(first)["version"]
		e.staffDo("admin", boss, "PUT", "/kols/"+k.id+"/stopped", map[string]bool{"stopped": stopped}, http.StatusNoContent)
		if got := e.queue(k); (got == "") != stopped {
			t.Fatalf("stopped %v: queue %q", stopped, got)
		}
		if stopped {
			e.desk("PUT", "/queue/"+first, map[string]any{"version": version, "grade": 4}, http.StatusNotFound)
		}
	}
}

func TestRule_QueueSaysWhoLooks(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	a, b := e.newStaff("review"), e.newStaff("review")
	var f []string
	for range 3 {
		f = append(f, e.kolFolder(k, "f"))
		e.kolPost(k, f[len(f)-1], "t", 0, 0)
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
	e.staffDo("review", b, "PUT", "/queue/"+f[0], e.verdict(f[0], 4, nil), http.StatusNoContent)
}

// How many folders were given 夯 today, in Beijing: verdicts on edits and on added videos do not count.
func TestRule_TopOfToday(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	top := func(at time.Time) float64 {
		t.Helper()
		e.now = at
		return e.desk("GET", "/queue", nil, http.StatusOK)["top"].(float64)
	}
	midnight := time.Date(2026, 12, 27, 16, 0, 0, 0, time.UTC)
	evening, tomorrow := midnight.Add(24*time.Hour-time.Second), midnight.Add(24*time.Hour)
	others, othersTomorrow := top(evening), top(tomorrow) // the clock of other tests may be later
	expect := func(when string, at time.Time, want float64) {
		t.Helper()
		if got := top(at); got != want {
			t.Fatalf("%s: %v, want %v", when, got, want)
		}
	}
	yesterday, f, g := e.kolFolder(k, "yesterday"), e.kolFolder(k, "f"), e.kolFolder(k, "g")
	for _, folder := range []string{yesterday, f, g} {
		e.kolPost(k, folder, "t", 0, 0)
	}
	e.now = midnight.Add(-time.Second)
	e.judge(yesterday, 1)
	e.now = midnight
	e.judge(f, 1)
	expect("one", evening, others+1)
	e.repost(k, f)
	e.judge(f, 1)
	expect("the same folder", evening, others+1)
	e.judge(g, 2)
	e.edit(k, e.postOf(g), "x", 0, 0)
	e.judge(g, 1)
	e.addVideo(g, "v", 5)
	e.judge(g, 1)
	expect("an edit and a video", evening, others+1)
	e.change(g, 2)
	e.change(g, 1)
	expect("changed to it", evening, others+2)
	expect("the next day", tomorrow, othersTomorrow)
}

// AC99: a verdict counts for what the reviewer saw.
func TestAC99_VerdictNeedsVersion(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	for _, c := range []struct {
		name string
		do   func(f, video string)
		want int
	}{
		{"edited", func(f, _ string) { e.edit(k, e.postOf(f), "x", 0, 0) }, 409},
		{"video deleted", func(_, v string) { e.kolDo(k, "DELETE", "/videos/"+v, nil, http.StatusNoContent) }, 409},
		{"another video ready", func(f, _ string) { e.addVideo(f, "v", 5) }, 409},
		{"judged by somebody else", func(f, _ string) { e.judge(f, 0) }, 409},
		{"posted again", func(f, _ string) { e.repost(k, f) }, 409},
		{"post deleted", func(f, _ string) { e.deletePost(k, f) }, 404},
		{"folder deleted", func(f, _ string) {
			e.deletePost(k, f)
			e.kolDo(k, "DELETE", "/folders/"+f, nil, http.StatusNoContent)
		}, 404},
	} {
		for _, online := range []bool{false, true} {
			f := e.kolFolder(k, "f")
			video := e.addVideo(f, "v", 5)
			e.kolPost(k, f, "t", 0, 0)
			if online {
				e.pass(f)
				video = e.addVideo(f, "v2", 5)
			}
			body := e.verdict(f, 1, nil)
			c.do(f, video)
			state := func() string {
				return e.text(`SELECT CONCAT(COALESCE((SELECT GROUP_CONCAT(id, ':', status, ':', COALESCE(grade, '')) FROM posts WHERE folder_id = ?), ''), '/',
					COALESCE((SELECT GROUP_CONCAT(id, ':', status) FROM videos WHERE folder_id = ?), ''), '/', (SELECT COUNT(*) FROM verdicts WHERE folder_id = ?))`, f, f, f)
			}
			before := state()
			e.desk("PUT", "/queue/"+f, body, c.want)
			if after := state(); after != before {
				t.Errorf("%s: %s became %s", c.name, before, after)
			}
		}
	}
	// The same for the verdicts given later.
	f := e.folderOfPost(e.published(k))
	body := e.verdict(f, 1, nil)
	e.addVideo(f, "v", 5)
	e.desk("PUT", "/folders/"+f+"/verdict", body, http.StatusConflict)
	e.change(f, 0)
	e.desk("POST", "/folders/"+f+"/again", map[string]any{"version": body["version"]}, http.StatusConflict)
	e.desk("PUT", "/queue/"+f, e.verdict(f, 1, nil), http.StatusConflict) // nothing waits
	f = e.folderOfPost(e.published(k))
	body = e.verdict(f, 1, nil)
	e.change(f, 0) // nothing but the status is different
	e.desk("PUT", "/folders/"+f+"/verdict", body, http.StatusConflict)
}

func TestRule_TwoReviewersOneVerdict(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	for range 10 {
		f := e.kolFolder(k, "f")
		e.kolPost(k, f, "t", 0, 0)
		var wg sync.WaitGroup
		var codes [2]int
		for i := range codes {
			s, body := e.newStaff("review"), e.verdict(f, []int{0, 4}[i], nil)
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

// A video whose transcoding ends while a verdict is being written was not seen by the reviewer.
func TestRule_TranscodeEndsDuringVerdict(t *testing.T) {
	e := newEnv(t)
	db := newFaultDB(t)
	e.serve(db.DB)
	k := e.newKol()
	f := e.kolFolder(k, "f")
	seen, late := e.addVideo(f, "seen", 5), e.addVideo(f, "late", 2)
	e.kolPost(k, f, "t", 0, 0)
	body := e.verdict(f, 4, nil)
	for i, before := range []string{"UPDATE posts SET status", "UPDATE posts SET published_at"} {
		db.setFault(func(q string, _ []driver.NamedValue) (bool, error) {
			if strings.HasPrefix(q, before) {
				e.exec(`UPDATE videos SET status = 5 WHERE id = ? AND status = 2`, late)
			}
			return true, nil
		})
		e.desk("PUT", "/queue/"+f, body, http.StatusNoContent)
		db.setFault(nil)
		if e.videoRow(seen) != "3" || e.videoRow(late) != "5" || e.queue(k) != f+":videos" {
			t.Fatalf("round %d: seen %s, late %s, queue %q", i, e.videoRow(seen), e.videoRow(late), e.queue(k))
		}
		seen, late = late, e.addVideo(f, "later", 2)
		body = e.verdict(f, 4, nil)
	}
}

// AC101: what is different from the last time somebody judged the folder.
func TestAC101_ItemShowsChanges(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	f := e.kolFolder(k, "f")
	a, b := e.addVideo(f, "a", 5), e.addVideo(f, "b", 5)
	e.kolPost(k, f, "old words", 0, 0)
	changes := func(it map[string]any) string {
		var out []string
		for _, v := range it["videos"].([]any) {
			out = append(out, fmt.Sprint(v.(map[string]any)["title"], ":", v.(map[string]any)["change"]))
		}
		return strings.Join(out, " ") + fmt.Sprint(" gone", it["videos_gone"])
	}
	it := e.item(f)
	if it["kind"] != "new" || it["text"] != "old words" || it["text_before"] != nil || it["rejected"] != nil || it["live"] != nil || changes(it) != "a:<nil> b:<nil> gone[]" {
		t.Fatalf("the first time: %v", it)
	}
	e.pass(f)
	it = e.item(f)
	if it["kind"] != nil || it["waiting_since"] != nil || it["live"].(map[string]any)["grade"] != 4.0 || changes(it) != "a:same b:same gone[]" {
		t.Fatalf("nothing waits: %v", it)
	}
	e.kolDo(k, "DELETE", "/videos/"+b, nil, http.StatusNoContent)
	e.addVideo(f, "c", 5)
	e.repost(k, f) // the same comparison
	it = e.item(f)
	if it["kind"] != "repost" || it["text"] != "once more" || it["text_before"] != "old words" || changes(it) != "a:same c:new gone[b]" {
		t.Fatalf("posted again: %v", it)
	}
	e.judge(f, 0)
	e.kolDo(k, "PATCH", "/videos/"+a, map[string]string{"title": "renamed"}, http.StatusOK)
	it = e.item(f)
	if r := it["rejected"].(map[string]any); r["reason"] != "画质差" || it["again"] != true || it["text_before"] != nil || changes(it) != "renamed:same c:same gone[]" {
		t.Fatalf("turned down: %v", it)
	}
}

// The files of a picture have a new name in every version; what is in them tells whether a reviewer has seen it.
func TestRule_ChangedPictures(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	k := we.newKol()
	f := we.kolFolder(k, "f")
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
	id := we.livePost(k, f, 1, 3)
	if got := pictures(); got != "same same same gone 0" {
		t.Fatalf("unchanged: %s", got)
	}
	_, tokens := we.edit(k, id, "", 1, 3, 0, 2)
	we.uploadAll(tokens, png, "")
	if got := pictures(); got != "same same new gone 1" {
		t.Fatalf("edited: %s", got)
	}

	// A picture sent once more ends after the last one has completed the post and a reviewer has it before him.
	g := we.kolFolder(k, "g")
	_, tokens = we.kolPost(k, g, "", 1, 2)
	we.uploadAll(tokens[:1], png, "")
	var body map[string]any
	we.static.OnPut = func(string) {
		we.static.OnPut = nil
		we.uploadAll(tokens[1:], png, "")
		body = we.verdict(g, 4, nil)
	}
	we.uploadAll(tokens[:1], makeImage(t, "other.png", 30, 20), "")
	we.desk("PUT", "/queue/"+g, body, http.StatusConflict)
	we.pass(g)
}

// AC102: the verdicts so far, and what can still be done about each.
func TestAC102_History(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	word := fmt.Sprint("w", k.id, "%") // which is no wildcard in a search
	f := e.kolFolder(k, "folder "+word)
	e.kolPost(k, f, "text "+word+" in it", 0, 0)
	e.judge(f, 0)
	e.edit(k, e.postOf(f), "other words", 0, 0)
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
	for _, bad := range []string{"grade=5", "grade=x", "cursor=!!", "limit=0"} {
		e.desk("GET", "/verdicts?"+bad, nil, http.StatusBadRequest)
	}
	e.change(f, 2)
	e.change(f, 0)
	e.desk("POST", "/folders/"+f+"/again", map[string]any{"version": e.item(f)["version"]}, http.StatusNoContent)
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

// AC104: users and KOLs never learn that there are grades.
func TestAC104_GradeNeverLeaves(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser()
	for grade := range 5 {
		f := e.kolFolder(k, "f")
		v := e.addVideo(f, "v", 5)
		e.kolPost(k, f, "t", 0, 0)
		e.judge(f, grade)
		e.save(u.token, f)
		for _, c := range []call{
			{host: findHost, path: "/api/v1/feed"}, {host: findHost, path: "/api/v1/feed?kol_id=" + k.id}, {host: findHost, path: "/api/v1/kols/" + k.id},
			{path: "/api/v1/saves", token: u.token}, {path: "/api/v1/folders/" + f, token: u.token}, {path: "/api/v1/saves/" + f + "/videos", token: u.token},
			{path: "/api/v1/kol/me", token: k.token}, {path: "/api/v1/kol/posts", token: k.token}, {path: "/api/v1/kol/folders", token: k.token},
			{path: "/api/v1/kol/folders/" + f + "/videos", token: k.token}, {path: "/api/v1/kol/stats?by=day", token: k.token},
			{method: "PUT", path: "/api/v1/kol/posts/" + e.postOf(f), token: k.token, body: map[string]any{"text": "x", "media_type": 0, "media_count": 0, "keep": []int{}}},
			{method: "PATCH", path: "/api/v1/kol/videos/" + v, token: k.token, body: map[string]string{"title": "x"}},
		} {
			if c.method == "" {
				c.method = "GET"
			}
			w := e.raw(c)
			if w.Code >= 400 && !(grade == 0 && c.path == "/api/v1/folders/"+f || grade == 0 && strings.HasPrefix(c.path, "/api/v1/saves/")) {
				t.Fatalf("%s = %d %s", c.path, w.Code, w.Body)
			}
			if body := w.Body.String(); strings.Contains(body, "grade") || strings.Contains(body, "rank") {
				t.Fatalf("%s tells: %s", c.path, body)
			}
		}
	}
}

// AC108: a dot for a post that is new to its followers, and not for anything done to an old one.
func TestAC108_FollowDot(t *testing.T) {
	e := newEnv(t)
	k, quiet, u := e.newKol(), e.newKol(), e.createUser()
	token := e.discoverToken(u)
	old := e.folderOfPost(e.published(k))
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
	e.addVideo(old, "v", 5)
	e.pass(old)
	expect("a video added", none)
	e.edit(k, e.postOf(old), "x", 0, 0)
	e.pass(old)
	expect("edited", none)
	e.change(old, 0)
	e.change(old, 4)
	expect("taken down and back", none)
	e.repost(k, old)
	e.pass(old)
	expect("posted again", none)

	later()
	f := e.kolFolder(quiet, "f")
	e.kolPost(quiet, f, "t", 0, 0)
	expect("sent in", none)
	e.pass(f)
	expect("passed", "k:false quiet:true")
	e.kolDo(quiet, "PUT", "/posts/"+e.postOf(f)+"/hidden", map[string]bool{"hidden": true}, http.StatusOK)
	expect("hidden", none)
	e.kolDo(quiet, "PUT", "/posts/"+e.postOf(f)+"/hidden", map[string]bool{"hidden": false}, http.StatusOK)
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
	g := e.kolFolder(quiet, "g")
	e.kolPost(quiet, g, "t", 0, 0)
	e.judge(g, 0)
	expect("turned down", none)
	e.edit(quiet, e.postOf(g), "better", 0, 0)
	e.pass(g)
	expect("passed the second time", "k:false quiet:true")

	// What counts is when it passed: the publish time is from before the visit.
	h := e.kolFolder(quiet, "h")
	e.kolPost(quiet, h, "t", 0, 0)
	later()
	e.kolPage(quiet.id, token)
	expect("looked while it waited", none)
	later()
	e.pass(h)
	expect("passed after the visit", "k:false quiet:true")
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
		f := e.kolFolder(k, "f")
		e.kolPost(k, f, "t", 0, 0)
		body := e.verdict(f, 4, nil)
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
	shown, hidden := e.folderOfPost(e.published(k)), e.folderOfPost(e.published(k))
	e.kolDo(k, "PUT", "/posts/"+e.postOf(hidden)+"/hidden", map[string]bool{"hidden": true}, http.StatusOK)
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
	e.desk("POST", "/folders/"+hidden+"/again", map[string]any{"version": e.item(hidden)["version"]}, http.StatusNoContent)
	if got := e.queue(k); got != "" {
		t.Fatalf("a stopped KOL's %s waits", got)
	}
	stop(k, false, false)
	if got := statuses(k); got != "5,4" || e.feedIDs("?kol_id="+k.id) != e.postOf(shown) || e.queue(k) != hidden+":again" {
		t.Fatalf("back: %s, queue %s", got, e.queue(k))
	}
}
