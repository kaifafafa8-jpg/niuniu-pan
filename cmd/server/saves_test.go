package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// M4 (KOL back office) does not exist yet, so KOL-side state is written straight into the tables.

func (e *env) exec(query string, args ...any) uint64 {
	e.t.Helper()
	res, err := testDB.Exec(query, args...)
	if err != nil {
		e.t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return uint64(id)
}

var kolSeq int

// folderWithPost creates a KOL, a folder and, unless postStatus is 0, its post in that status.
func (e *env) folderWithPost(postStatus int) (kolID, folderID string) {
	e.t.Helper()
	kolSeq++
	k := e.exec(`INSERT INTO kols (account, password_hash, name, created_at) VALUES (?, 'x', ?, ?)`,
		fmt.Sprintf("kol%d-%d", kolSeq, time.Now().UnixNano()), fmt.Sprintf("KOL %d", kolSeq), e.now)
	f := e.exec(`INSERT INTO folders (kol_id, name, created_at) VALUES (?, 'folder', ?)`, k, e.now)
	if postStatus != 0 {
		e.exec(`INSERT INTO posts (kol_id, folder_id, text, media_type, media_count, status, created_at)
			VALUES (?, ?, 't', 0, 0, ?, ?)`, k, f, postStatus, e.now)
	}
	return fmt.Sprint(k), fmt.Sprint(f)
}

func (e *env) addVideo(folderID, title string, status int) string {
	e.t.Helper()
	return fmt.Sprint(e.exec(`INSERT INTO videos (folder_id, title, status, size_bytes, duration_sec, created_at)
		VALUES (?, ?, ?, 1, 60, ?)`, folderID, title, status, e.now))
}

func (e *env) save(token, folderID string) (int, map[string]any) {
	e.t.Helper()
	return e.do(call{method: "POST", path: "/api/v1/saves", token: token, body: map[string]string{"folder_id": folderID}})
}

func (e *env) list(token, path string) []map[string]any {
	e.t.Helper()
	st, out := e.do(call{method: "GET", path: path, token: token})
	if st != http.StatusOK {
		e.t.Fatalf("GET %s = %d %v", path, st, out)
	}
	var items []map[string]any
	for _, it := range out["items"].([]any) {
		items = append(items, it.(map[string]any))
	}
	return items
}

func ids(items []map[string]any, key string) string {
	var s []string
	for _, it := range items {
		s = append(s, it[key].(string))
	}
	return strings.Join(s, ",")
}

func expectSaved(t *testing.T, st int, out map[string]any, folderID string, already bool) {
	t.Helper()
	if st != http.StatusOK || out["folder_id"] != folderID || out["already_saved"] != already {
		t.Fatalf("save = %d %v, want folder %s already_saved=%v", st, out, folderID, already)
	}
}

func TestAC06_SavedFolderShowsLatestKolNaming(t *testing.T) {
	e := newEnv(t)
	u := e.createUser()
	k := e.newKol()
	f := e.kolFolder(k, "folder")
	e.kolPost(k, f, "t", 0, 0)
	st, out := e.save(u.token, f)
	expectSaved(t, st, out, f, false)

	items := e.list(u.token, "/api/v1/saves")
	if len(items) != 1 || items[0]["folder_id"] != f || items[0]["name"] != "folder" ||
		items[0]["saved_at"] != e.now.Format(time.RFC3339) {
		t.Fatalf("saves = %v", items)
	}
	if kb := items[0]["kol"].(map[string]any); kb["id"] != k.id || kb["name"] != "KOL "+k.account || kb["avatar_url"] != nil {
		t.Fatalf("kol = %v, want id %s and no avatar yet", kb, k.id)
	}

	// The KOL renames the folder and itself in the back office; the avatar key is the transcoder's (AC17).
	e.kolDo(k, "PATCH", "/folders/"+f, map[string]string{"name": "新名字"}, http.StatusOK)
	e.kolDo(k, "PATCH", "/me", map[string]string{"name": "新KOL"}, http.StatusOK)
	e.exec(`UPDATE kols SET avatar_key = 'a1' WHERE id = ?`, k.id)
	items = e.list(u.token, "/api/v1/saves")
	kb := items[0]["kol"].(map[string]any)
	if items[0]["name"] != "新名字" || kb["name"] != "新KOL" ||
		kb["avatar_url"] != "https://"+staticHost+"/kols/"+k.id+"/a1.webp" {
		t.Fatalf("rename must show at once, got %v", items[0])
	}
	if folders := e.list(k.token, "/api/v1/kol/folders"); folders[0]["name"] != "新名字" {
		t.Fatalf("back office folders = %v", folders)
	}
}

func TestAC07_SaveTwiceIsIdempotent(t *testing.T) {
	e := newEnv(t)
	u := e.createUser()
	_, f := e.folderWithPost(5)
	st, out := e.save(u.token, f)
	expectSaved(t, st, out, f, false)
	st, out = e.save(u.token, f)
	expectSaved(t, st, out, f, true)
	if got := ids(e.list(u.token, "/api/v1/saves"), "folder_id"); got != f {
		t.Fatalf("saves = %s, want exactly %s", got, f)
	}

	// Concurrent first saves of one folder: exactly one reports a new save, one row exists.
	_, g := e.folderWithPost(5)
	const n = 20
	fresh := make(chan bool, n)
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() { // no t.Fatal off the test goroutine: report through the channel
			defer wg.Done()
			r := httptest.NewRequest("POST", "http://"+driveHost+"/api/v1/saves", strings.NewReader(`{"folder_id":"`+g+`"}`))
			r.Header.Set("Authorization", "Bearer "+u.token)
			w := httptest.NewRecorder()
			e.h.ServeHTTP(w, r)
			fresh <- w.Code == http.StatusOK && strings.Contains(w.Body.String(), `"already_saved":false`)
		}()
	}
	wg.Wait()
	close(fresh)
	count := 0
	for f := range fresh {
		if f {
			count++
		}
	}
	var rows int
	testDB.QueryRow(`SELECT COUNT(*) FROM user_saves WHERE user_id = ? AND folder_id = ?`, u.id, g).Scan(&rows)
	if count != 1 || rows != 1 {
		t.Fatalf("concurrent saves: %d reported new, %d rows; want 1 and 1", count, rows)
	}
}

func TestAC08_UnsaveAffectsOnlyThisUser(t *testing.T) {
	e := newEnv(t)
	a, b := e.createUser(), e.createUser()
	_, f := e.folderWithPost(5)
	e.save(a.token, f)
	e.save(b.token, f)

	for range 2 { // the second delete finds nothing and still answers 204
		if st, out := e.do(call{method: "DELETE", path: "/api/v1/saves/" + f, token: a.token}); st != http.StatusNoContent {
			t.Fatalf("DELETE = %d %v", st, out)
		}
	}
	if got := e.list(a.token, "/api/v1/saves"); len(got) != 0 {
		t.Fatalf("A's saves = %v, want empty", got)
	}
	if got := ids(e.list(b.token, "/api/v1/saves"), "folder_id"); got != f {
		t.Fatalf("B's saves = %s, want %s", got, f)
	}
	st, out := e.do(call{method: "DELETE", path: "/api/v1/saves/abc", token: a.token})
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
}

func TestAC09_HiddenPostKeepsSaversAndBlocksNewSaves(t *testing.T) {
	e := newEnv(t)
	a, b := e.createUser(), e.createUser()
	_, f := e.folderWithPost(5)
	v := e.addPlayableVideo(f, 3)
	e.setExpiry(a.id, e.now.Add(time.Hour))
	e.save(a.token, f)
	e.exec(`UPDATE posts SET status = 6 WHERE folder_id = ?`, f)

	// The saver keeps the folder, its videos and playback.
	saverKeeps := func() {
		t.Helper()
		if got := ids(e.list(a.token, "/api/v1/saves"), "folder_id"); got != f {
			t.Fatalf("saver must still see the folder, got %s", got)
		}
		if got := ids(e.list(a.token, "/api/v1/saves/"+f+"/videos"), "id"); got != v {
			t.Fatalf("saver must still see the videos, got %s", got)
		}
		expectKey(t, e.fetch(keyURLOf(t, expectM3u8(t, e.fetch(e.playURL(a.token, v)), 3))))
	}
	saverKeeps()
	st, out := e.save(a.token, f)
	expectSaved(t, st, out, f, true)
	st, out = e.save(b.token, f)
	expectErr(t, st, out, http.StatusConflict, "NOT_SAVABLE")

	for _, status := range []int{1, 2, 3} {
		_, g := e.folderWithPost(status)
		st, out := e.save(b.token, g)
		expectErr(t, st, out, http.StatusConflict, "NOT_SAVABLE")
	}
	_, noPost := e.folderWithPost(0)
	st, out = e.save(b.token, noPost)
	expectErr(t, st, out, http.StatusConflict, "NOT_SAVABLE")
	st, out = e.save(b.token, "999999999")
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	for _, bad := range []string{"", "abc", "-1", "1.5"} {
		st, out = e.save(b.token, bad)
		expectErr(t, st, out, http.StatusBadRequest, "INVALID_ARGUMENT")
		if out["error"].(map[string]any)["field"] != "folder_id" {
			t.Fatalf("field = %v, want folder_id", out)
		}
	}
	st, out = e.do(call{method: "POST", path: "/api/v1/saves", token: b.token, body: map[string]int{"folder_id": 1}})
	expectErr(t, st, out, http.StatusBadRequest, "INVALID_ARGUMENT")

	// A deleted post is the same as a hidden one for savers (D8); the folder cannot be saved anew.
	e.exec(`DELETE FROM posts WHERE folder_id = ?`, f)
	saverKeeps()
	st, out = e.save(a.token, f)
	expectSaved(t, st, out, f, true)
	st, out = e.save(b.token, f)
	expectErr(t, st, out, http.StatusConflict, "NOT_SAVABLE")
}

func TestAC10_NewVideosShowForSavers(t *testing.T) {
	e := newEnv(t)
	u, other := e.createUser(), e.createUser()
	_, f := e.folderWithPost(5)
	e.save(u.token, f)
	if got := e.list(u.token, "/api/v1/saves/"+f+"/videos"); len(got) != 0 {
		t.Fatalf("empty folder lists %v", got)
	}
	v1 := e.addVideo(f, "one", 3)
	e.addVideo(f, "transcoding", 2)
	e.addVideo(f, "failed", 4)
	v2 := e.addVideo(f, "two", 3)
	items := e.list(u.token, "/api/v1/saves/"+f+"/videos")
	if ids(items, "id") != v1+","+v2 || items[0]["title"] != "one" || items[0]["duration_sec"] != 60.0 {
		t.Fatalf("videos = %v, want only playable %s,%s in id order", items, v1, v2)
	}
	// Not saved: indistinguishable from a folder that does not exist, so ids cannot be probed.
	st, out := e.do(call{method: "GET", path: "/api/v1/saves/" + f + "/videos", token: other.token})
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
}

// Only the video half of AC11: deleting a folder is M4's cascade transaction, and its test lives there.
func TestAC11_DeletedVideoDisappearsForSavers(t *testing.T) {
	e := newEnv(t)
	u := e.createUser()
	_, f := e.folderWithPost(5)
	v1, v2 := e.addVideo(f, "a", 3), e.addVideo(f, "b", 3)
	e.save(u.token, f)
	e.exec(`DELETE FROM videos WHERE id = ?`, v1)
	if got := ids(e.list(u.token, "/api/v1/saves/"+f+"/videos"), "id"); got != v2 {
		t.Fatalf("videos = %s, want %s", got, v2)
	}
}

// Concurrency rule 2: a save takes the folder row FOR SHARE, so it waits for a folder delete holding
// FOR UPDATE and then sees the folder gone, instead of inserting a save that points at nothing.
func TestRule_SaveWaitsForFolderDelete(t *testing.T) {
	e := newEnv(t)
	u := e.createUser()
	_, f := e.folderWithPost(5)
	tx, err := testDB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var id uint64
	if err := tx.QueryRow(`SELECT id FROM folders WHERE id = ? FOR UPDATE`, f).Scan(&id); err != nil {
		t.Fatal(err)
	}
	done := make(chan int, 1)
	go func() {
		r := httptest.NewRequest("POST", "http://"+driveHost+"/api/v1/saves", strings.NewReader(`{"folder_id":"`+f+`"}`))
		r.Header.Set("Authorization", "Bearer "+u.token)
		w := httptest.NewRecorder()
		e.h.ServeHTTP(w, r)
		done <- w.Code
	}()
	select {
	case code := <-done:
		t.Fatalf("save finished with %d while the folder was locked for delete", code)
	case <-time.After(300 * time.Millisecond):
	}
	for _, q := range []string{`DELETE FROM posts WHERE folder_id = ?`, `DELETE FROM videos WHERE folder_id = ?`,
		`DELETE FROM user_saves WHERE folder_id = ?`, `DELETE FROM folders WHERE id = ?`} {
		if _, err := tx.Exec(q, f); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if code := <-done; code != http.StatusNotFound {
		t.Fatalf("save after the delete = %d, want 404", code)
	}
	var rows int
	testDB.QueryRow(`SELECT COUNT(*) FROM user_saves WHERE folder_id = ?`, f).Scan(&rows)
	if rows != 0 {
		t.Fatalf("%d orphan saves left", rows)
	}
}

func TestRule_Pagination(t *testing.T) {
	e := newEnv(t)
	u := e.createUser()
	var folders []string
	for range 5 { // all saved in the same second: ties break on folder_id
		_, f := e.folderWithPost(5)
		e.save(u.token, f)
		folders = append([]string{f}, folders...)
	}
	_, later := e.folderWithPost(5)
	e.now = e.now.Add(time.Second)
	e.save(u.token, later)
	want := append([]string{later}, folders...)

	walk := func(path string, key string) []string {
		var got []string
		cursor := ""
		for page := 0; page < 100; page++ {
			st, out := e.do(call{method: "GET", path: path + "?limit=2" + cursor, token: u.token})
			if st != http.StatusOK {
				t.Fatalf("%s = %d %v", path, st, out)
			}
			for _, it := range out["items"].([]any) {
				got = append(got, it.(map[string]any)[key].(string))
			}
			if out["next_cursor"] == nil {
				return got
			}
			cursor = "&cursor=" + out["next_cursor"].(string)
		}
		t.Fatalf("%s never ended", path)
		return nil
	}
	if got := walk("/api/v1/saves", "folder_id"); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("saves pages = %v, want %v", got, want)
	}

	f := folders[0]
	var vids []string
	for i := range 101 {
		vids = append(vids, e.addVideo(f, fmt.Sprint(i), 3))
	}
	if got := walk("/api/v1/saves/"+f+"/videos", "id"); strings.Join(got, ",") != strings.Join(vids, ",") {
		t.Fatalf("video pages = %v, want %v", got, vids)
	}
	if got := e.list(u.token, "/api/v1/saves/"+f+"/videos"); len(got) != 20 {
		t.Fatalf("default limit gave %d items, want 20", len(got))
	}
	if got := e.list(u.token, "/api/v1/saves/"+f+"/videos?limit=200"); len(got) != 100 {
		t.Fatalf("limit=200 gave %d items, want 100", len(got))
	}
	// "MQ" is "1", the one-field cursor of before v1.5; the list's cursor is (position, id) now.
	for _, q := range []string{"limit=0", "limit=abc", "limit=-1", "cursor=!!!", "cursor=eA", "cursor=MQ", "cursor=MXwyfDM"} {
		st, out := e.do(call{method: "GET", path: "/api/v1/saves/" + f + "/videos?" + q, token: u.token})
		expectErr(t, st, out, http.StatusBadRequest, "INVALID_ARGUMENT")
	}
	// Well-formed but outside DATETIME's range: must be 400, not a driver error turned into 500.
	for _, cur := range []string{"eA", "OTk5OTk5OTk5OTk5OTl8MQ", "LTF8MQ", "MjUzNDAyMzAwODAwfDE"} {
		st, out := e.do(call{method: "GET", path: "/api/v1/saves?cursor=" + cur, token: u.token})
		expectErr(t, st, out, http.StatusBadRequest, "INVALID_ARGUMENT")
	}
}
