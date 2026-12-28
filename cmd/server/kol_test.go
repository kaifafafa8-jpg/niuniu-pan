package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/sign"
)

type kolAccount struct {
	id, account, token string
}

// newKol inserts a KOL who is logged in: a first login (see login_test.go) costs half a second of bcrypt.
func (e *env) newKol() kolAccount {
	e.t.Helper()
	kolSeq++
	k := kolAccount{account: fmt.Sprintf("kol_%d_%d", kolSeq, time.Now().UnixNano())}
	k.token = "token of " + k.account
	hash := sha256.Sum256([]byte("kol:" + k.token))
	k.id = fmt.Sprint(e.exec(`INSERT INTO kols (account, password_hash, name, fans_base, token_hash, created_at) VALUES (?, 'x', ?, 7, ?, ?)`,
		k.account, "KOL "+k.account, hash[:], e.now))
	return k
}

// kolDo is a KOL back-office call that must answer want.
func (e *env) kolDo(k kolAccount, method, path string, body any, want int) map[string]any {
	e.t.Helper()
	st, out := e.do(call{method: method, path: "/api/v1/kol" + path, token: k.token, body: body})
	if st != want {
		e.t.Fatalf("%s /kol%s = %d %v, want %d", method, path, st, out, want)
	}
	return out
}

// kolFolder makes a folder. It comes with its post, a text one that is not sent in.
func (e *env) kolFolder(k kolAccount, name string) string {
	e.t.Helper()
	p, _ := e.kolPost(k, name, "text", 0, 0)
	return p["id"].(string)
}

// post is what its KOL sees of a folder's post.
func (e *env) post(k kolAccount, folderID string) map[string]any {
	e.t.Helper()
	return e.kolDo(k, "GET", "/posts/"+folderID, nil, http.StatusOK)
}

// send is the click on 提交审核, which must do.
func (e *env) send(k kolAccount, folderID string) map[string]any {
	e.t.Helper()
	return e.kolDo(k, "PUT", "/posts/"+folderID+"/sent", map[string]any{"sent": true, "from": e.post(k, folderID)["version"]}, http.StatusOK)
}

// cancel is the click on 取消送审.
func (e *env) cancel(k kolAccount, folderID string) map[string]any {
	e.t.Helper()
	return e.kolDo(k, "PUT", "/posts/"+folderID+"/sent", map[string]any{"sent": false}, http.StatusOK)
}

func (e *env) hide(k kolAccount, folderID string, hidden bool) map[string]any {
	e.t.Helper()
	return e.kolDo(k, "PUT", "/posts/"+folderID+"/hidden", map[string]bool{"hidden": hidden}, http.StatusOK)
}

// kolVideo creates an uploading video and returns its id and upload token.
func (e *env) kolVideo(k kolAccount, folderID string, size int64) (string, map[string]any) {
	e.t.Helper()
	out := e.kolDo(k, "POST", "/folders/"+folderID+"/videos", map[string]any{"title": " IMG_2033.mp4 ", "size_bytes": size}, http.StatusCreated)
	return out["video"].(map[string]any)["id"].(string), out["upload"].(map[string]any)
}

func TestAC17_KolEditsProfileAndSeesFans(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	for i := range 3 {
		u := e.createUser()
		e.exec(`INSERT INTO follows (user_id, kol_id, created_at, seen_at) VALUES (?, ?, ?, ?)`, u.id, k.id, e.now.Add(time.Duration(i)), e.now)
	}
	me := e.kolDo(k, "PATCH", "/me", map[string]string{"name": "  新名字 ", "bio": " 简介 "}, http.StatusOK)
	if me["name"] != "新名字" || me["bio"] != "简介" || me["fans_base"] != 7.0 || me["fans"] != 10.0 || me["avatar_url"] != nil {
		t.Fatalf("after patch = %v", me)
	}
	// Absent fields stay; an empty bio is allowed, an empty name is not.
	me = e.kolDo(k, "PATCH", "/me", map[string]string{"bio": ""}, http.StatusOK)
	if me["name"] != "新名字" || me["bio"] != "" {
		t.Fatalf("bio cleared = %v", me)
	}
	for _, body := range []map[string]string{
		{"name": "   "},
		{"name": strings.Repeat("名", 33)},
		{"bio": strings.Repeat("b", 501)},
	} {
		st, out := e.do(call{method: "PATCH", path: "/api/v1/kol/me", token: k.token, body: body})
		expectErr(t, st, out, http.StatusBadRequest, "INVALID_ARGUMENT")
	}
	e.kolDo(k, "PATCH", "/me", map[string]string{"name": strings.Repeat("名", 32)}, http.StatusOK)

	up := e.kolDo(k, "POST", "/me/avatar-upload", nil, http.StatusOK)["upload"].(map[string]any)
	if up["url"] != "https://upload."+backendHost+"/files/" || up["max_bytes"] != float64(2<<20) ||
		up["expires_at"] != e.now.Add(24*time.Hour).Format(time.RFC3339) {
		t.Fatalf("avatar upload = %v", up)
	}
	c, err := sign.ParseUploadToken(sign.Key(testSignMaster, "upload"), up["token"].(string), e.now)
	if err != nil || c.Kind != sign.KindAvatar || c.TargetID != k.id || c.MaxBytes != 2<<20 || c.Slot != 0 {
		t.Fatalf("avatar token claims = %+v %v", c, err)
	}
}

func TestAC19_KolSeesOnlyOwnResources(t *testing.T) {
	e := newEnv(t)
	owner, other := e.newKol(), e.newKol()
	f := e.kolFolder(owner, "mine")
	v, _ := e.kolVideo(owner, f, 100)
	e.kolFolder(other, "theirs")

	if items := e.list(other.token, "/api/v1/kol/posts?list=draft"); len(items) != 1 || items[0]["folder_name"] != "theirs" {
		t.Fatalf("other's posts = %v", items)
	}
	if out := e.kolDo(other, "GET", "/posts/counts", nil, http.StatusOK); out["draft"] != 1.0 {
		t.Fatalf("other's counts = %v", out)
	}
	version := e.post(owner, f)["version"]
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"PATCH", "/folders/" + f, map[string]string{"name": "x"}},
		{"GET", "/posts/" + f, nil},
		{"PUT", "/posts/" + f, map[string]any{"from": version, "text": "x", "media_type": 0, "keep": []any{}}},
		{"PUT", "/posts/" + f + "/sent", map[string]any{"sent": true, "from": version}},
		{"PUT", "/posts/" + f + "/hidden", map[string]bool{"hidden": true}},
		{"PUT", "/posts/" + f + "/pinned", map[string]bool{"pinned": true}},
		{"DELETE", "/posts/" + f + "/draft", nil},
		{"DELETE", "/posts/" + f, nil},
		{"DELETE", "/posts/abc", nil},
		{"GET", "/folders/" + f + "/videos", nil},
		{"POST", "/folders/" + f + "/videos", map[string]any{"title": "x", "size_bytes": 1}},
		{"PATCH", "/videos/" + v, map[string]string{"title": "x"}},
		{"DELETE", "/videos/" + v, nil},
		{"POST", "/videos/" + v + "/cover-upload", nil},
		{"PUT", "/folders/" + f + "/video-order", map[string]any{"video_ids": []string{v}}},
		{"PATCH", "/folders/999999999", map[string]string{"name": "x"}},
		{"DELETE", "/videos/abc", nil},
	} {
		st, out := e.do(call{method: c.method, path: "/api/v1/kol" + c.path, token: other.token, body: c.body})
		expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	}
	// Nothing changed for the owner.
	if items := e.list(owner.token, "/api/v1/kol/folders/"+f+"/videos"); len(items) != 1 || items[0]["title"] != "IMG_2033.mp4" {
		t.Fatalf("owner's videos = %v", items)
	}
}

func TestRule_KolFolderAndVideoEdits(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	f := e.kolFolder(k, "  first ")
	if p := e.post(k, f); p["folder_name"] != "first" {
		t.Fatalf("folder = %v", p)
	}
	if out := e.kolDo(k, "PATCH", "/folders/"+f, map[string]string{"name": "renamed"}, http.StatusOK); out["name"] != "renamed" {
		t.Fatalf("rename = %v", out)
	}
	e.kolDo(k, "PATCH", "/folders/"+f, map[string]string{"name": "renamed"}, http.StatusOK) // unchanged name is fine
	if p := e.post(k, f); p["folder_name"] != "renamed" {
		t.Fatalf("renamed = %v", p)
	}

	v, up := e.kolVideo(k, f, 4<<30)
	if up["max_bytes"] != float64(4<<30) {
		t.Fatalf("upload = %v", up)
	}
	videos := e.list(k.token, "/api/v1/kol/folders/"+f+"/videos")
	want := map[string]any{"id": v, "title": "IMG_2033.mp4", "duration_sec": nil, "cover_url": nil, "status": 1.0,
		"size_bytes": float64(4 << 30), "reason": nil, "created_at": e.now.Format(time.RFC3339)}
	if fmt.Sprint(videos) != fmt.Sprint([]map[string]any{want}) {
		t.Fatalf("videos = %v", videos)
	}
	if out := e.kolDo(k, "PATCH", "/videos/"+v, map[string]string{"title": " 第一集 "}, http.StatusOK); out["title"] != "第一集" || out["status"] != 1.0 {
		t.Fatalf("rename video = %v", out)
	}

	for _, c := range []struct {
		method, path string
		body         any
		field        string
	}{
		{"PATCH", "/folders/" + f, map[string]string{"name": " "}, "name"},
		{"PATCH", "/folders/" + f, map[string]string{"name": strings.Repeat("x", 65)}, "name"},
		{"PATCH", "/folders/" + f, map[string]any{"name": 3}, "name"},
		{"PATCH", "/folders/" + f, map[string]string{}, "name"},
		{"POST", "/folders/" + f + "/videos", map[string]any{"title": "", "size_bytes": 1}, "title"},
		{"POST", "/folders/" + f + "/videos", map[string]any{"title": "t", "size_bytes": 0}, "size_bytes"},
		{"POST", "/folders/" + f + "/videos", map[string]any{"title": "t", "size_bytes": 4<<30 + 1}, "size_bytes"},
		{"PATCH", "/videos/" + v, map[string]string{"title": strings.Repeat("x", 129)}, "title"},
	} {
		st, out := e.do(call{method: c.method, path: "/api/v1/kol" + c.path, token: k.token, body: c.body})
		expectErr(t, st, out, http.StatusBadRequest, "INVALID_ARGUMENT")
		if out["error"].(map[string]any)["field"] != c.field {
			t.Fatalf("%s %s: field = %v, want %s", c.method, c.path, out, c.field)
		}
	}

	e.videos.Seed(media.SegmentObject(e.parseUint(v), 0), []byte("ts"), e.now)
	e.kolDo(k, "DELETE", "/videos/"+v, nil, http.StatusNoContent)
	if items := e.list(k.token, "/api/v1/kol/folders/"+f+"/videos"); len(items) != 0 {
		t.Fatalf("after delete = %v", items)
	}
	e.waitNoObjects(media.VideoPrefix(e.parseUint(v)))
	st, out := e.do(call{method: "DELETE", path: "/api/v1/kol/videos/" + v, token: k.token})
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
}

func TestRule_KolPagination(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	f := e.kolFolder(k, "f")
	var videos []string
	for range 3 {
		v, _ := e.kolVideo(k, f, 1)
		videos = append(videos, v)
	}
	page := e.kolDo(k, "GET", "/folders/"+f+"/videos?limit=2", nil, http.StatusOK)
	if items := page["items"].([]any); len(items) != 2 || items[0].(map[string]any)["id"] != videos[0] {
		t.Fatalf("videos page 1 = %v", page)
	}
	page = e.kolDo(k, "GET", "/folders/"+f+"/videos?limit=2&cursor="+page["next_cursor"].(string), nil, http.StatusOK)
	if items := page["items"].([]any); len(items) != 1 || items[0].(map[string]any)["id"] != videos[2] || page["next_cursor"] != nil {
		t.Fatalf("videos page 2 = %v", page)
	}
	for _, path := range []string{"/folders/" + f + "/videos?cursor=", "/posts?list=draft&cursor="} {
		st, out := e.do(call{method: "GET", path: "/api/v1/kol" + path + httpx.Cursor("x"), token: k.token})
		expectErr(t, st, out, http.StatusBadRequest, "INVALID_ARGUMENT")
	}
}

// AC11: a deleted video is gone for those who saved the folder too, with its stored segments. The folder stays, empty.
func TestAC11_DeletedVideoDisappearsForSavers(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser()
	f := e.published(k)
	v := e.addPlayableVideo(f, 3)
	e.videos.Seed(media.SegmentObject(e.parseUint(v), 0), []byte("ts"), e.now)
	st, out := e.save(u.token, f)
	expectSaved(t, st, out)

	e.kolDo(k, "DELETE", "/videos/"+v, nil, http.StatusNoContent)
	if items := e.list(u.token, "/api/v1/saves"); len(items) != 1 || items[0]["video_count"] != 0.0 {
		t.Fatalf("saver sees %v", items)
	}
	if items := e.list(u.token, "/api/v1/saves/"+f+"/videos"); len(items) != 0 {
		t.Fatalf("saver still sees %v", items)
	}
	st, out = e.play(u.token, v)
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	e.waitNoObjects(media.VideoPrefix(e.parseUint(v)))
}

func (e *env) parseUint(s string) uint64 {
	e.t.Helper()
	var n uint64
	if _, err := fmt.Sscan(s, &n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

// waitNoObjects waits for the API's after-commit delete, which runs off the request.
func (e *env) waitNoObjects(prefix string) {
	e.t.Helper()
	for range 200 {
		if len(e.videos.Keys(prefix)) == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	e.t.Fatalf("objects under %s were not deleted: %v", prefix, e.videos.Keys(prefix))
}

// race holds the folder's row with lock, checks that the call waits for it, runs competitor (if any) in the same
// transaction, commits and returns the call's response.
func (e *env) race(folderID, lock string, c call, competitor func(tx *sql.Tx)) (int, map[string]any) {
	e.t.Helper()
	tx, err := testDB.Begin()
	if err != nil {
		e.t.Fatal(err)
	}
	defer tx.Rollback()
	var id uint64
	if err := tx.QueryRow(`SELECT id FROM folders WHERE id = ? `+lock, folderID).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- e.raw(c) }()
	select {
	case w := <-done:
		e.t.Fatalf("%s %s finished with %d while the folder was locked", c.method, c.path, w.Code)
	case <-time.After(300 * time.Millisecond):
	}
	if competitor != nil {
		competitor(tx)
	}
	if err := tx.Commit(); err != nil {
		e.t.Fatal(err)
	}
	w := <-done
	var out map[string]any
	json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

// Concurrency rule 2: everything a KOL does to a post or a video locks the folder row first, and with FOR UPDATE, so that
// it also waits for a save, which holds it FOR SHARE. Then it sees the folder as the one before has left it.
func TestRule_KolWritesLockFolderFirst(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	kolCall := func(method, path string, body any) call {
		return call{method: method, path: "/api/v1/kol" + path, token: k.token, body: body}
	}
	do := func(query string, args ...any) func(tx *sql.Tx) {
		return func(tx *sql.Tx) {
			if _, err := tx.Exec(query, args...); err != nil {
				t.Fatal(err)
			}
		}
	}
	saveDraft := func(f string) call {
		return kolCall("PUT", "/posts/"+f, map[string]any{"from": e.post(k, f)["version"], "text": "x", "media_type": 0, "keep": []any{}})
	}

	draft := func() string { f := e.kolFolder(k, "f"); e.addVideo(f, "v", 5); return f }
	sent := func() string { f := draft(); e.send(k, f); return f }
	online := func() string { return e.published(k) }
	edited := func() string { f := online(); e.edit(k, f, "x", 0, 0); return f }
	video := func(f string) string { return e.text(`SELECT MAX(id) FROM videos WHERE folder_id = ?`, f) }
	inside := func(f string) string {
		return e.text(`SELECT CONCAT((SELECT CONCAT_WS(' ', id, status, pinned_at, (SELECT MAX(id) FROM posts WHERE edit_of = p.id)) FROM posts p WHERE folder_id = ?),
			COALESCE((SELECT GROUP_CONCAT(id, title, position) FROM videos WHERE folder_id = ?), ''))`, f, f)
	}
	for name, c := range map[string]struct {
		folder func() string
		call   func(f string) call
		want   int
	}{
		"save a draft": {draft, saveDraft, 200},
		"send in": {draft, func(f string) call {
			return kolCall("PUT", "/posts/"+f+"/sent", map[string]any{"sent": true, "from": e.post(k, f)["version"]})
		}, 200},
		"cancel":       {sent, func(f string) call { return kolCall("PUT", "/posts/"+f+"/sent", map[string]any{"sent": false}) }, 200},
		"drop a draft": {edited, func(f string) call { return kolCall("DELETE", "/posts/"+f+"/draft", nil) }, 200},
		"delete":       {draft, func(f string) call { return kolCall("DELETE", "/posts/"+f, nil) }, 204},
		"hide":         {online, func(f string) call { return kolCall("PUT", "/posts/"+f+"/hidden", map[string]bool{"hidden": true}) }, 200},
		"pin":          {online, func(f string) call { return kolCall("PUT", "/posts/"+f+"/pinned", map[string]bool{"pinned": true}) }, 200},
		"add a video": {draft, func(f string) call {
			return kolCall("POST", "/folders/"+f+"/videos", map[string]any{"title": "t", "size_bytes": 1})
		}, 201},
		"rename a video": {draft, func(f string) call { return kolCall("PATCH", "/videos/"+video(f), map[string]string{"title": "x"}) }, 200},
		"delete a video": {draft, func(f string) call { return kolCall("DELETE", "/videos/"+video(f), nil) }, 204},
		"order the videos": {draft, func(f string) call {
			return kolCall("PUT", "/folders/"+f+"/video-order", map[string]any{"video_ids": []string{video(f)}})
		}, 204},
	} {
		f := c.folder()
		if st, out := e.race(f, "FOR SHARE", c.call(f), nil); st != c.want {
			t.Fatalf("%s = %d %v, want %d", name, st, out, c.want)
		}
		f = c.folder()
		before := inside(f)
		if st, out := e.race(f, "FOR UPDATE", c.call(f), do(`DELETE FROM folders WHERE id = ?`, f)); st != http.StatusNotFound || inside(f) != before {
			t.Fatalf("%s in a folder that is gone = %d %v, inside %s, before %s", name, st, out, inside(f), before)
		}
		e.exec(`DELETE FROM posts WHERE folder_id = ?`, f)
	}

	// What the one before has done counts: sent in, nothing can be saved, added or deleted any more.
	sendIn := func(f string) func(tx *sql.Tx) { return do(`UPDATE folders SET sent_at = ? WHERE id = ?`, e.now, f) }
	for _, c := range []func(f string) call{saveDraft,
		func(f string) call { return kolCall("DELETE", "/posts/"+f, nil) },
		func(f string) call { return kolCall("DELETE", "/videos/"+video(f), nil) },
		func(f string) call {
			return kolCall("POST", "/folders/"+f+"/videos", map[string]any{"title": "t", "size_bytes": 1})
		}} {
		f := draft()
		st, out := e.race(f, "FOR UPDATE", c(f), sendIn(f))
		expectErr(t, st, out, http.StatusConflict, "INVALID_STATE")
	}
	// The order of the videos too: one more makes it stale.
	f := draft()
	v1 := video(f)
	v2 := e.addVideo(f, "v2", 5)
	e.exec(`UPDATE videos SET position = 9 WHERE id = ?`, v2)
	st, out := e.race(f, "FOR UPDATE", kolCall("PUT", "/folders/"+f+"/video-order", map[string]any{"video_ids": []string{v2, v1}}),
		do(`INSERT INTO videos (folder_id, position, title, status, size_bytes, created_at) VALUES (?, 10, 't', 1, 1, ?)`, f, e.now))
	expectErr(t, st, out, http.StatusConflict, "INVALID_STATE")
	if got := e.text(`SELECT position FROM videos WHERE id = ?`, v2); got != "9" {
		t.Fatal("a stale order was stored")
	}
	// A pin is not lost to a new version that takes the row's place at the same time.
	for range 10 {
		f, version := draft(), ""
		version = e.post(k, f)["version"].(string)
		var wg sync.WaitGroup
		wg.Go(func() { e.pin(k, f, true) })
		wg.Go(func() {
			if st, out := e.tryEdit(k, f, version, "x", 0, []any{}); st != http.StatusOK {
				t.Errorf("save = %d %v", st, out)
			}
		})
		wg.Wait()
		if p := e.post(k, f); p["pinned"] != true || p["text"] != "x" {
			t.Fatalf("%v", p)
		}
	}
}

// What takes back a submission that has come to nothing reads after it has the folder: with an older view it would take
// back one that has just succeeded.
func TestRule_ClearReadsAfterLock(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	f := e.kolFolder(k, "f")
	v := e.addVideo(f, "v", 1)
	st, out := e.race(f, "FOR UPDATE", call{method: "PATCH", path: "/api/v1/kol/videos/" + v, token: k.token, body: map[string]string{"title": "x"}}, func(tx *sql.Tx) {
		e.exec(`UPDATE videos SET status = 5 WHERE id = ?`, v)
		if _, err := tx.Exec(`UPDATE folders SET sent_at = ? WHERE id = ?`, e.now, f); err != nil {
			t.Fatal(err)
		}
	})
	if st != http.StatusOK || e.post(k, f)["list"] != "waiting" {
		t.Fatalf("rename = %d %v, the post is %v", st, out, e.post(k, f))
	}
}
