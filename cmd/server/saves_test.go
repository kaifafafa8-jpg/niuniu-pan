package main

import (
	"database/sql/driver"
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
		e.addPost(fmt.Sprint(k), fmt.Sprint(f), postStatus)
	}
	return fmt.Sprint(k), fmt.Sprint(f)
}

// addPost inserts a text post in any status, those that only a verdict gives included.
func (e *env) addPost(kolID, folderID string, status int) string {
	e.t.Helper()
	var publishedAt, grade any
	if status == 5 || status == 6 || status == 8 {
		publishedAt, grade = e.now, 4
	}
	return fmt.Sprint(e.exec(`INSERT INTO posts (kol_id, folder_id, text, media_type, media_count, status, published_at, grade, created_at)
		VALUES (?, ?, 't', 0, 0, ?, ?, ?, ?)`, kolID, folderID, status, publishedAt, grade, e.now))
}

func (e *env) addVideo(folderID, title string, status int) string {
	e.t.Helper()
	var readyAt any
	if status == 3 {
		readyAt = e.now
	}
	return fmt.Sprint(e.exec(`INSERT INTO videos (folder_id, title, status, size_bytes, duration_sec, created_at, ready_at)
		VALUES (?, ?, ?, 1, 60, ?, ?)`, folderID, title, status, e.now, readyAt))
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

func expectSaved(t *testing.T, st int, out map[string]any) {
	t.Helper()
	if st != http.StatusNoContent {
		t.Fatalf("save = %d %v, want 204", st, out)
	}
}

func TestAC06_SavedFolderShowsLatestKolNaming(t *testing.T) {
	e := newEnv(t)
	u := e.createUser()
	k := e.newKol()
	f := e.kolFolder(k, "folder")
	e.livePost(k, f, 0, 0)
	st, out := e.save(u.token, f)
	expectSaved(t, st, out)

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
		objectOf(kb["avatar_url"]) != "kols/"+k.id+"/a1.bin" {
		t.Fatalf("rename must show at once, got %v", items[0])
	}
	if folders := e.list(k.token, "/api/v1/kol/folders"); folders[0]["name"] != "新名字" {
		t.Fatalf("back office folders = %v", folders)
	}
}

// AC7: a folder saved again moves to the first place, as a new one would, and is still listed once.
func TestAC07_RepeatedSaveMovesToTop(t *testing.T) {
	e := newEnv(t)
	u := e.createUser()
	_, f := e.folderWithPost(5)
	_, g := e.folderWithPost(5)
	for i, folder := range []string{f, g, f} {
		e.now = e.now.Add(time.Minute)
		st, out := e.save(u.token, folder)
		expectSaved(t, st, out)
		items := e.list(u.token, "/api/v1/saves")
		if want := []string{f, g + "," + f, f + "," + g}[i]; ids(items, "folder_id") != want || items[0]["saved_at"] != rfc(e.now) {
			t.Fatalf("saves = %v, want %s", items, want)
		}
	}
	st, out := e.save(u.token, f) // again in the same second
	expectSaved(t, st, out)

	// Concurrent first saves of one folder all succeed, and one row exists.
	_, h := e.folderWithPost(5)
	const n = 20
	codes := make([]int, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { codes[i], _ = e.save(u.token, h) })
	}
	wg.Wait()
	for _, c := range codes {
		if c != http.StatusNoContent {
			t.Fatalf("concurrent saves = %v", codes)
		}
	}
	if got := ids(e.list(u.token, "/api/v1/saves"), "folder_id"); got != h+","+f+","+g {
		t.Fatalf("saves = %s", got)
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
	expectSaved(t, st, out)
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
	expectSaved(t, st, out)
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

// AC51: the save sheet's content. Looking is not opening: seen_at stays.
func TestAC51_FolderShownBeforeSaving(t *testing.T) {
	e := newEnv(t)
	u := e.createUser()
	k := e.newKol()
	f := e.kolFolder(k, "f")
	e.livePost(k, f, 0, 0)
	var vids []string
	for i := range 21 {
		vids = append(vids, e.addVideo(f, fmt.Sprint(i), 3))
	}
	vids[0], vids[20] = vids[20], vids[0]
	order := append([]string{e.addVideo(f, "transcoding", 2), e.addVideo(f, "failed", 4)}, vids...)
	if st, out := e.setOrder(k, f, order...); st != http.StatusNoContent {
		t.Fatalf("order = %d %v", st, out)
	}
	st, out := e.do(call{method: "GET", path: "/api/v1/folders/" + f, token: u.token})
	if st != http.StatusOK || out["kol"].(map[string]any)["name"] != "KOL "+k.account || out["video_count"] != 21.0 {
		t.Fatalf("folder = %d %v", st, out)
	}
	var got []string
	for _, v := range out["videos"].([]any) {
		got = append(got, v.(map[string]any)["id"].(string))
	}
	if strings.Join(got, ",") != strings.Join(vids[:20], ",") {
		t.Fatalf("videos = %v, want the first 20 of %v", got, vids)
	}
	if v := out["videos"].([]any)[0].(map[string]any); v["title"] != "20" || v["duration_sec"] != 60.0 || v["cover_url"] != nil {
		t.Fatalf("video = %v", v)
	}
	st, out = e.save(u.token, f)
	expectSaved(t, st, out)
}

func TestRule_FolderPreview(t *testing.T) {
	e := newEnv(t)
	saver, other := e.createUser(), e.createUser()
	preview := func(u account, folder string) (int, map[string]any) {
		return e.do(call{method: "GET", path: "/api/v1/folders/" + folder, token: u.token})
	}
	_, f := e.folderWithPost(5)
	st, out := preview(other, f)
	if st != http.StatusOK || out["video_count"] != 0.0 || len(out["videos"].([]any)) != 0 {
		t.Fatalf("empty folder = %d %v", st, out)
	}
	e.save(saver.token, f)
	e.now = e.now.Add(time.Minute)
	e.addVideo(f, "new", 3)

	// Hidden or deleted, only those who saved it can still look, as only they can still save.
	for _, change := range []string{`UPDATE posts SET status = 6 WHERE folder_id = ?`, `DELETE FROM posts WHERE folder_id = ?`} {
		e.exec(change, f)
		if st, out := preview(saver, f); st != http.StatusOK || out["video_count"] != 1.0 {
			t.Fatalf("saver after %q = %d %v", change, st, out)
		}
		st, out := preview(other, f)
		expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	}
	for _, status := range []int{0, 1, 2, 3, 4, 7, 8} {
		_, g := e.folderWithPost(status)
		st, out := preview(saver, g)
		expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	}
	for _, id := range []string{"999999999", "0", "abc"} {
		st, out := preview(saver, id)
		expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	}
	// Taken down, it is empty for those who saved it too.
	k := e.newKol()
	g := e.folderOfPost(e.published(k))
	e.addVideo(g, "v", 3)
	e.save(saver.token, g)
	e.change(g, 0)
	if st, out := preview(saver, g); st != http.StatusOK || out["video_count"] != 0.0 || len(out["videos"].([]any)) != 0 {
		t.Fatalf("taken down = %d %v", st, out)
	}
	e.exec(`DELETE FROM user_saves WHERE folder_id = ?`, g)
	// Looking is not opening.
	if s := e.list(saver.token, "/api/v1/saves")[0]; s["has_update"] != true || s["seen_at"] != s["saved_at"] {
		t.Fatalf("after the previews: %v", s)
	}
}

func (e *env) pinFolder(u account, folderID string, pinned bool) (int, map[string]any) {
	e.t.Helper()
	method := "DELETE"
	if pinned {
		method = "PUT"
	}
	return e.do(call{method: method, path: "/api/v1/saves/" + folderID + "/pin", token: u.token})
}

func TestAC53_PinnedFolders(t *testing.T) {
	e := newEnv(t)
	u, other := e.createUser(), e.createUser()
	_, f := e.folderWithPost(5)
	_, g := e.folderWithPost(5)
	for _, folder := range []string{f, g} {
		e.now = e.now.Add(time.Second)
		e.save(u.token, folder)
		e.save(other.token, folder)
	}
	pins := func(u account) string {
		t.Helper()
		var out []string
		for _, s := range e.list(u.token, "/api/v1/saves") {
			out = append(out, fmt.Sprintf("%v:%v", s["folder_id"], s["pinned"]))
		}
		return strings.Join(out, ",")
	}
	for _, step := range []struct {
		folder     string
		pinned     bool
		pinF, pinG bool
	}{{f, true, true, false}, {f, true, true, false}, {g, true, true, true}, {f, false, false, true}, {f, false, false, true}} {
		if st, out := e.pinFolder(u, step.folder, step.pinned); st != http.StatusNoContent {
			t.Fatalf("%v = %d %v", step, st, out)
		}
		// The order is still by saved_at: the page puts the pinned ones on top.
		if want := fmt.Sprintf("%s:%v,%s:%v", g, step.pinG, f, step.pinF); pins(u) != want {
			t.Fatalf("after %v: %s, want %s", step, pins(u), want)
		}
	}
	if want := g + ":false," + f + ":false"; pins(other) != want {
		t.Fatalf("another user's folders = %s, want %s", pins(other), want)
	}
	_, unsaved := e.folderWithPost(5)
	for _, id := range []string{unsaved, "999999999", "abc"} {
		for _, pinned := range []bool{true, false} {
			st, out := e.pinFolder(u, id, pinned)
			expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
		}
	}
}

// AC54 and AC55 as the API answers them: has_update until the folder is opened, and ready_at against the
// seen_at the list gave before that tells which videos are new.
func TestAC54_UpdateMarkUntilOpened(t *testing.T) {
	e := newEnv(t)
	u, other := e.createUser(), e.createUser()
	_, f := e.folderWithPost(5)
	first := e.addVideo(f, "first", 3)
	e.now = e.now.Add(time.Minute)
	saved := e.now
	e.save(u.token, f)
	e.save(other.token, f)
	folder := func(u account) map[string]any {
		t.Helper()
		return e.list(u.token, "/api/v1/saves")[0]
	}
	if s := folder(u); s["has_update"] != false || s["seen_at"] != rfc(saved) {
		t.Fatalf("just saved: %v", s)
	}
	e.now = e.now.Add(time.Minute)
	ready := e.now
	second := e.addVideo(f, "second", 3)
	e.now = e.now.Add(time.Minute)
	s := folder(u)
	if s["has_update"] != true || s["seen_at"] != rfc(saved) || s["video_count"] != 2.0 {
		t.Fatalf("after a new video: %v", s)
	}
	items := e.list(u.token, "/api/v1/saves/"+f+"/videos?limit=1")
	if items[0]["id"] != first || items[0]["ready_at"].(string) > s["seen_at"].(string) {
		t.Fatalf("the old video counts as new: %v", items)
	}
	opened := e.now
	if s := folder(u); s["has_update"] != false || s["seen_at"] != rfc(opened) {
		t.Fatalf("after it was opened: %v", s)
	}
	if s := folder(other); s["has_update"] != true {
		t.Fatalf("another user's folder: %v", s)
	}
	// The next page of the list is not another opening.
	e.now = e.now.Add(time.Minute)
	st, out := e.do(call{method: "GET", path: "/api/v1/saves/" + f + "/videos?limit=1", token: u.token})
	opened = e.now
	e.now = e.now.Add(time.Minute)
	st, out = e.do(call{method: "GET", path: "/api/v1/saves/" + f + "/videos?limit=1&cursor=" + out["next_cursor"].(string), token: u.token})
	if v := out["items"].([]any)[0].(map[string]any); st != http.StatusOK || v["id"] != second || v["ready_at"] != rfc(ready) {
		t.Fatalf("second page = %d %v", st, out)
	}
	if s := folder(u); s["seen_at"] != rfc(opened) {
		t.Fatalf("seen_at = %v, want %s", s["seen_at"], rfc(opened))
	}
}

// Only a video that became playable is an update.
func TestRule_UpdateMark(t *testing.T) {
	e := newEnv(t)
	u := e.createUser()
	k := e.newKol()
	f := e.kolFolder(k, "f")
	e.livePost(k, f, 0, 0)
	a, b := e.addVideo(f, "a", 3), e.addVideo(f, "b", 3)
	c := e.addVideo(f, "transcoding", 2) // its upload began before the save, and will not be ready until after it
	e.save(u.token, f)
	e.now = e.now.Add(time.Minute)
	mark := func() bool { return e.list(u.token, "/api/v1/saves")[0]["has_update"].(bool) }
	e.kolDo(k, "PATCH", "/folders/"+f, map[string]string{"name": "renamed"}, http.StatusOK)
	e.kolDo(k, "PATCH", "/videos/"+a, map[string]string{"title": "renamed"}, http.StatusOK)
	e.exec(`UPDATE videos SET cover_key = 'c' WHERE id = ?`, a)
	if st, out := e.setOrder(k, f, c, b, a); st != http.StatusNoContent {
		t.Fatalf("reorder = %d %v", st, out)
	}
	e.addVideo(f, "failed", 4)
	e.exec(`DELETE FROM videos WHERE id = ?`, b)
	if mark() {
		t.Fatal("marked without a new playable video")
	}
	e.exec(`UPDATE videos SET status = 3, ready_at = ? WHERE id = ?`, e.now, c)
	if !mark() {
		t.Fatal("not marked after a video became playable")
	}
	e.exec(`DELETE FROM videos WHERE folder_id = ?`, f)
	if mark() {
		t.Fatal("marked although the new video is gone")
	}
	// Nobody opens a folder they did not save.
	stranger := e.createUser()
	st, out := e.do(call{method: "GET", path: "/api/v1/saves/" + f + "/videos", token: stranger.token})
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
}

// A video that becomes playable while the folder is being opened must not be lost: at worst it is marked although the
// page has just shown it.
func TestRule_UpdateMarkWhileOpening(t *testing.T) {
	e := newEnv(t)
	db := newFaultDB(t)
	e.serve(db.DB)
	u := e.createUser()
	_, f := e.folderWithPost(5)
	v := e.addVideo(f, "v", 2)
	e.save(u.token, f)
	db.setFault(func(q string, _ []driver.NamedValue) (bool, error) {
		if strings.HasPrefix(q, "SELECT id, position, title") {
			e.now = e.now.Add(time.Minute)
			e.exec(`UPDATE videos SET status = 3, ready_at = ? WHERE id = ?`, e.now, v)
		}
		return true, nil
	})
	e.list(u.token, "/api/v1/saves/"+f+"/videos")
	if s := e.list(u.token, "/api/v1/saves")[0]; s["has_update"] != true {
		t.Fatalf("after the opening: %v", s)
	}
}

func TestRule_RepeatSaveKeepsPinAndUpdate(t *testing.T) {
	e := newEnv(t)
	u, other := e.createUser(), e.createUser()
	_, f := e.folderWithPost(5)
	e.save(u.token, f)
	e.save(other.token, f)
	e.pinFolder(u, f, true)
	first := e.now
	e.now = e.now.Add(time.Minute)
	e.addVideo(f, "new", 3)
	e.now = e.now.Add(time.Minute)
	e.save(u.token, f)
	if s := e.list(u.token, "/api/v1/saves")[0]; s["pinned"] != true || s["has_update"] != true || s["seen_at"] != rfc(first) || s["saved_at"] != rfc(e.now) {
		t.Fatalf("saved again: %v", s)
	}
	if s := e.list(other.token, "/api/v1/saves")[0]; s["saved_at"] != rfc(first) {
		t.Fatalf("saved again by another user: %v", s)
	}
	e.do(call{method: "DELETE", path: "/api/v1/saves/" + f, token: u.token})
	e.save(u.token, f)
	if s := e.list(u.token, "/api/v1/saves")[0]; s["pinned"] != false || s["has_update"] != false || s["seen_at"] != rfc(e.now) {
		t.Fatalf("deleted, then saved: %v", s)
	}
}
