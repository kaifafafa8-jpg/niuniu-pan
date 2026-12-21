package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/sign"
)

type kolAccount struct {
	id, account, password, token string
}

// newKol inserts a KOL (as `admin kol create` would, but at bcrypt's minimum cost to keep tests fast)
// and logs it in.
func (e *env) newKol() kolAccount {
	e.t.Helper()
	kolSeq++
	k := kolAccount{account: fmt.Sprintf("kol-%d-%d", kolSeq, time.Now().UnixNano()), password: "correct horse"}
	hash, _ := bcrypt.GenerateFromPassword([]byte(k.password), bcrypt.MinCost)
	k.id = fmt.Sprint(e.exec(`INSERT INTO kols (account, password_hash, name, fans_base, created_at) VALUES (?, ?, ?, 7, ?)`,
		k.account, hash, "KOL "+k.account, e.now))
	k.token = e.kolLogin(k.account, k.password)
	return k
}

func (e *env) kolLogin(account, password string) string {
	e.t.Helper()
	st, out := e.do(call{method: "POST", path: "/api/v1/kol/login", body: map[string]string{"account": account, "password": password}})
	if st != http.StatusOK {
		e.t.Fatalf("kol login = %d %v", st, out)
	}
	return out["token"].(string)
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

func (e *env) kolFolder(k kolAccount, name string) string {
	e.t.Helper()
	return e.kolDo(k, "POST", "/folders", map[string]string{"name": name}, http.StatusCreated)["id"].(string)
}

// kolVideo creates an uploading video and returns its id and upload token.
func (e *env) kolVideo(k kolAccount, folderID string, size int64) (string, map[string]any) {
	e.t.Helper()
	out := e.kolDo(k, "POST", "/folders/"+folderID+"/videos", map[string]any{"title": " IMG_2033.mp4 ", "size_bytes": size}, http.StatusCreated)
	return out["video"].(map[string]any)["id"].(string), out["upload"].(map[string]any)
}

func TestAC16_KolLoginIsSeparateFromUsers(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	u := e.createUser()
	me := e.kolDo(k, "GET", "/me", nil, http.StatusOK)
	if me["id"] != k.id || me["account"] != k.account {
		t.Fatalf("kol me = %v", me)
	}
	st, out := e.do(call{method: "GET", path: "/api/v1/kol/me", token: u.token})
	expectErr(t, st, out, http.StatusUnauthorized, "UNAUTHENTICATED")
	st, out = e.me(k.token)
	expectErr(t, st, out, http.StatusUnauthorized, "UNAUTHENTICATED")

	for _, body := range []map[string]string{
		{"account": k.account, "password": "wrong"},
		{"account": "no-such-account", "password": k.password},
		{"account": k.account},
	} {
		st, out = e.do(call{method: "POST", path: "/api/v1/kol/login", body: body, ip: "10.9.0.1"})
		expectErr(t, st, out, http.StatusUnauthorized, "KOL_LOGIN_FAILED")
	}

	// D5: a new login ends the previous one.
	second := e.kolLogin(k.account, k.password)
	st, out = e.do(call{method: "GET", path: "/api/v1/kol/me", token: k.token})
	expectErr(t, st, out, http.StatusUnauthorized, "UNAUTHENTICATED")
	if st, _ := e.do(call{method: "GET", path: "/api/v1/kol/me", token: second}); st != http.StatusOK {
		t.Fatalf("latest kol token got %d", st)
	}
	// The KOL API accepts only its own origin (v1.3): not the discover page, and not the user shell either.
	for _, origin := range []string{"https://" + discoverHost, "https://" + driveHost} {
		st, out = e.do(call{method: "GET", path: "/api/v1/kol/me", token: second, origin: origin})
		expectErr(t, st, out, http.StatusForbidden, "FORBIDDEN_ORIGIN")
	}
	if st, _ := e.do(call{method: "GET", path: "/api/v1/kol/me", token: second, origin: "https://" + kolHost}); st != http.StatusOK {
		t.Fatalf("kol origin got %d", st)
	}
	st, out = e.do(call{host: discoverHost, method: "GET", path: "/api/v1/kol/me", token: second})
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
}

func TestRule_KolLoginRateLimit(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	bad := call{method: "POST", path: "/api/v1/kol/login", ip: "10.8.0.1", body: map[string]string{"account": k.account, "password": "x"}}
	good := bad
	good.body = map[string]string{"account": k.account, "password": k.password}
	for i := range 5 {
		if st, out := e.do(bad); st != http.StatusUnauthorized {
			t.Fatalf("failure %d = %d %v", i+1, st, out)
		}
	}
	st, out := e.do(good)
	expectErr(t, st, out, http.StatusTooManyRequests, "RATE_LIMITED")
	// The limit is per account + IP: the same account from another IP still logs in.
	other := good
	other.ip = "10.8.0.2"
	if st, out := e.do(other); st != http.StatusOK {
		t.Fatalf("other IP = %d %v", st, out)
	}
	e.now = e.now.Add(10 * time.Minute)
	if st, out := e.do(good); st != http.StatusOK {
		t.Fatalf("after the window = %d %v", st, out)
	}
	// Accounts match exactly: another spelling is another (missing) account and cannot log in.
	variant := good
	variant.ip = "10.8.0.3"
	for _, a := range []string{strings.ToUpper(k.account), k.account + " ", k.account + "  "} {
		variant.body = map[string]string{"account": a, "password": k.password}
		st, out = e.do(variant)
		expectErr(t, st, out, http.StatusUnauthorized, "KOL_LOGIN_FAILED")
	}
	// Parallel guesses cannot all slip under the limit.
	e.now = e.now.Add(10 * time.Minute)
	var wg sync.WaitGroup
	var mu sync.Mutex
	evaluated := 0
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if st, _ := e.do(bad); st == http.StatusUnauthorized {
				mu.Lock()
				evaluated++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if evaluated != 5 {
		t.Fatalf("%d parallel guesses were evaluated, want 5", evaluated)
	}
	// One IP gets at most its 401 budget (30 a minute) of bcrypt, whatever account names it rotates through.
	e.now = e.now.Add(10 * time.Minute)
	for i := range 30 {
		e.do(call{method: "POST", path: "/api/v1/kol/login", ip: "10.8.0.9", body: map[string]string{"account": fmt.Sprint("x", i), "password": "x"}})
	}
	st, out = e.do(call{method: "POST", path: "/api/v1/kol/login", ip: "10.8.0.9", body: map[string]string{"account": k.account, "password": k.password}})
	expectErr(t, st, out, http.StatusTooManyRequests, "RATE_LIMITED")
	// A missing account is limited the same way, so the limiter does not reveal which accounts exist.
	ghost := bad
	ghost.body = map[string]string{"account": "ghost", "password": "x"}
	for range 5 {
		e.do(ghost)
	}
	st, out = e.do(ghost)
	expectErr(t, st, out, http.StatusTooManyRequests, "RATE_LIMITED")
}

func TestAC17_KolEditsProfileAndSeesFans(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	for i := range 3 {
		u := e.createUser()
		e.exec(`INSERT INTO follows (user_id, kol_id, created_at) VALUES (?, ?, ?)`, u.id, k.id, e.now.Add(time.Duration(i)))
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
	if up["url"] != "https://upload."+driveHost+"/files/" || up["max_bytes"] != float64(2<<20) ||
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

	if items := e.list(other.token, "/api/v1/kol/folders"); len(items) != 1 || items[0]["name"] != "theirs" {
		t.Fatalf("other's folders = %v", items)
	}
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"PATCH", "/folders/" + f, map[string]string{"name": "x"}},
		{"DELETE", "/folders/" + f, nil},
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
	folders := e.list(k.token, "/api/v1/kol/folders")
	if len(folders) != 1 || folders[0]["name"] != "first" || folders[0]["post_id"] != nil ||
		folders[0]["created_at"] != e.now.Format(time.RFC3339) {
		t.Fatalf("folders = %v", folders)
	}
	if out := e.kolDo(k, "PATCH", "/folders/"+f, map[string]string{"name": "renamed"}, http.StatusOK); out["name"] != "renamed" {
		t.Fatalf("rename = %v", out)
	}
	e.kolDo(k, "PATCH", "/folders/"+f, map[string]string{"name": "renamed"}, http.StatusOK) // unchanged name is fine

	v, up := e.kolVideo(k, f, 4<<30)
	if up["max_bytes"] != float64(4<<30) {
		t.Fatalf("upload = %v", up)
	}
	videos := e.list(k.token, "/api/v1/kol/folders/"+f+"/videos")
	want := map[string]any{"id": v, "title": "IMG_2033.mp4", "duration_sec": nil, "cover_url": nil, "status": 1.0,
		"size_bytes": float64(4 << 30), "created_at": e.now.Format(time.RFC3339)}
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
		{"POST", "/folders", map[string]string{"name": " "}, "name"},
		{"POST", "/folders", map[string]string{"name": strings.Repeat("x", 65)}, "name"},
		{"POST", "/folders", map[string]any{"name": 3}, "name"},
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
	var folders []string
	for i := range 3 {
		folders = append(folders, e.kolFolder(k, fmt.Sprint("f", i)))
	}
	page := e.kolDo(k, "GET", "/folders?limit=2", nil, http.StatusOK)
	items := page["items"].([]any)
	if len(items) != 2 || items[0].(map[string]any)["id"] != folders[2] || page["next_cursor"] == nil {
		t.Fatalf("page 1 = %v", page)
	}
	page = e.kolDo(k, "GET", "/folders?limit=2&cursor="+page["next_cursor"].(string), nil, http.StatusOK)
	items = page["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["id"] != folders[0] || page["next_cursor"] != nil {
		t.Fatalf("page 2 = %v", page)
	}
	var videos []string
	for range 3 {
		v, _ := e.kolVideo(k, folders[0], 1)
		videos = append(videos, v)
	}
	page = e.kolDo(k, "GET", "/folders/"+folders[0]+"/videos?limit=2", nil, http.StatusOK)
	page = e.kolDo(k, "GET", "/folders/"+folders[0]+"/videos?limit=2&cursor="+page["next_cursor"].(string), nil, http.StatusOK)
	if items := page["items"].([]any); len(items) != 1 || items[0].(map[string]any)["id"] != videos[2] {
		t.Fatalf("videos page 2 = %v", page)
	}
	st, out := e.do(call{method: "GET", path: "/api/v1/kol/folders?cursor=" + httpx.Cursor("0"), token: k.token})
	expectErr(t, st, out, http.StatusBadRequest, "INVALID_ARGUMENT")
}

// AC11 with the folder half: deleting a folder removes its videos, every save of it and the videos'
// stored segments; a saver's 【文件】 tab no longer shows it and its videos no longer play.
func TestAC11_DeletedFolderDisappearsForSavers(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	f := e.kolFolder(k, "to delete")
	e.exec(`INSERT INTO posts (kol_id, folder_id, text, media_type, media_count, status, created_at) VALUES (?, ?, 't', 0, 0, 5, ?)`, k.id, f, e.now)
	v := e.addPlayableVideo(f, 3)
	e.videos.Seed(media.SegmentObject(e.parseUint(v), 0), []byte("ts"), e.now)
	u := e.createUser()
	st, out := e.save(u.token, f)
	expectSaved(t, st, out, f, false)
	// D1: the post blocks the delete until the KOL deletes the post (D8, M5); simulated here.
	st, out = e.do(call{method: "DELETE", path: "/api/v1/kol/folders/" + f, token: k.token})
	expectErr(t, st, out, http.StatusConflict, "FOLDER_HAS_POST")
	if items := e.list(k.token, "/api/v1/kol/folders"); items[0]["post_id"] == nil {
		t.Fatalf("folder list hides its post: %v", items)
	}
	e.exec(`DELETE FROM posts WHERE folder_id = ?`, f)

	e.kolDo(k, "DELETE", "/folders/"+f, nil, http.StatusNoContent)
	if items := e.list(u.token, "/api/v1/saves"); len(items) != 0 {
		t.Fatalf("saver still sees %v", items)
	}
	st, out = e.do(call{method: "GET", path: "/api/v1/saves/" + f + "/videos", token: u.token})
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	st, out = e.play(u.token, v)
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	var n int
	testDB.QueryRow(`SELECT COUNT(*) FROM videos WHERE folder_id = ?`, f).Scan(&n)
	if n != 0 {
		t.Fatalf("%d videos left", n)
	}
	e.waitNoObjects(media.VideoPrefix(e.parseUint(v)))
	st, out = e.do(call{method: "DELETE", path: "/api/v1/kol/folders/" + f, token: k.token})
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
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

// Concurrency rule 2: creating a video, posting, deleting a folder, setting the video order, deleting a
// video and renaming one each lock the folder row first. Each case holds that lock in a transaction of its
// own, as the competing operation would: the request must wait for it, then see the folder as that
// transaction left it.
func TestRule_FolderLockedFirst(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	// race holds the folder row with lock, checks that c waits for it, runs competitor (if any) in the same
	// transaction, commits and returns c's response.
	race := func(folderID, lock string, c call, competitor func(tx *sql.Tx)) (int, map[string]any) {
		t.Helper()
		tx, err := testDB.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		var id uint64
		if err := tx.QueryRow(`SELECT id FROM folders WHERE id = ? `+lock, folderID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		done := make(chan *httptest.ResponseRecorder, 1)
		go func() { done <- e.raw(c) }()
		select {
		case w := <-done:
			t.Fatalf("%s %s finished with %d while the folder was locked", c.method, c.path, w.Code)
		case <-time.After(300 * time.Millisecond):
		}
		if competitor != nil {
			competitor(tx)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		w := <-done
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	deleteFolder := func(id string) func(tx *sql.Tx) {
		return func(tx *sql.Tx) {
			if _, err := tx.Exec(`DELETE FROM folders WHERE id = ?`, id); err != nil {
				t.Fatal(err)
			}
		}
	}
	count := func(query, id string) int {
		var n int
		if err := testDB.QueryRow(query, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	newVideo := func(f string) call {
		return call{method: "POST", path: "/api/v1/kol/folders/" + f + "/videos", token: k.token,
			body: map[string]any{"title": "t", "size_bytes": 1}}
	}
	newPost := func(f string) call {
		return call{method: "POST", path: "/api/v1/kol/posts", token: k.token,
			body: map[string]any{"folder_id": f, "text": "t", "media_type": 0, "media_count": 0}}
	}
	delFolder := func(f string) call {
		return call{method: "DELETE", path: "/api/v1/kol/folders/" + f, token: k.token}
	}

	// FOR UPDATE, not FOR SHARE: all three wait for a save, which holds the folder FOR SHARE.
	for _, c := range []struct {
		call func(string) call
		want int
	}{{newVideo, http.StatusCreated}, {newPost, http.StatusCreated}, {delFolder, http.StatusNoContent}} {
		f := e.kolFolder(k, "share")
		if st, out := race(f, "FOR SHARE", c.call(f), nil); st != c.want {
			t.Fatalf("%s %s = %d %v, want %d", c.call(f).method, c.call(f).path, st, out, c.want)
		}
	}

	// A video created while its folder is being deleted: the folder is gone once the request may look.
	f := e.kolFolder(k, "video")
	st, out := race(f, "FOR UPDATE", newVideo(f), deleteFolder(f))
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	if n := count(`SELECT COUNT(*) FROM videos WHERE folder_id = ?`, f); n != 0 {
		t.Fatalf("%d videos in a deleted folder", n)
	}

	// A post created while its folder is being deleted: the same.
	f = e.kolFolder(k, "post")
	st, out = race(f, "FOR UPDATE", newPost(f), deleteFolder(f))
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	if n := count(`SELECT COUNT(*) FROM posts WHERE folder_id = ?`, f); n != 0 {
		t.Fatalf("%d posts on a deleted folder", n)
	}

	// A folder deleted while a post is being created on it: the delete sees the post (D1).
	f = e.kolFolder(k, "delete")
	st, out = race(f, "FOR UPDATE", delFolder(f), func(tx *sql.Tx) {
		if _, err := tx.Exec(`INSERT INTO posts (kol_id, folder_id, text, media_type, media_count, status, created_at)
			VALUES (?, ?, 't', 0, 0, 5, ?)`, k.id, f, e.now); err != nil {
			t.Fatal(err)
		}
	})
	expectErr(t, st, out, http.StatusConflict, "FOLDER_HAS_POST")
	if n := count(`SELECT COUNT(*) FROM folders WHERE id = ?`, f); n != 1 {
		t.Fatal("folder deleted under its post")
	}

	// Deleting and renaming a video wait too: the video order reads the folder's videos without locking
	// them, trusting the folder lock to keep the set fixed.
	f = e.kolFolder(k, "video edits")
	v, _ := e.kolVideo(k, f, 1)
	if st, out := race(f, "FOR SHARE", call{method: "PATCH", path: "/api/v1/kol/videos/" + v, token: k.token,
		body: map[string]any{"title": "renamed"}}, nil); st != http.StatusOK {
		t.Fatalf("rename against a save's lock = %d %v, want 200", st, out)
	}
	if st, out := race(f, "FOR SHARE", call{method: "DELETE", path: "/api/v1/kol/videos/" + v, token: k.token}, nil); st != http.StatusNoContent {
		t.Fatalf("delete video against a save's lock = %d %v, want 204", st, out)
	}

	// The video order waits for a save's FOR SHARE too, and checks the folder's videos only once it holds
	// the lock: a video created meanwhile makes the order stale.
	setOrder := func(f string, ids ...string) call {
		return call{method: "PUT", path: "/api/v1/kol/folders/" + f + "/video-order", token: k.token,
			body: map[string]any{"video_ids": ids}}
	}
	f = e.kolFolder(k, "order")
	v1, _ := e.kolVideo(k, f, 1)
	v2, _ := e.kolVideo(k, f, 1)
	if st, out := race(f, "FOR SHARE", setOrder(f, v2, v1), nil); st != http.StatusNoContent {
		t.Fatalf("video order against a save's lock = %d %v, want 204", st, out)
	}
	st, out = race(f, "FOR UPDATE", setOrder(f, v1, v2), func(tx *sql.Tx) {
		if _, err := tx.Exec(`INSERT INTO videos (folder_id, position, title, status, size_bytes, created_at)
			VALUES (?, 3, 't', 1, 1, ?)`, f, e.now); err != nil {
			t.Fatal(err)
		}
	})
	expectErr(t, st, out, http.StatusConflict, "INVALID_STATE")
	if n := count(`SELECT COUNT(*) FROM videos WHERE folder_id = ? AND position = 1 AND id = `+v2, f); n != 1 {
		t.Fatal("a stale order was stored")
	}
}
