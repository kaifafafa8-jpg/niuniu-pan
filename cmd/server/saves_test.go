package main

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
)

// saved is a folder as it stands in the drive of a user who has saved it.
func (e *env) saved(u account, id string) map[string]any {
	e.t.Helper()
	for _, s := range e.list(u.token, "/api/v1/saves") {
		if s["folder_id"] == id {
			return s
		}
	}
	e.t.Fatalf("folder %s is not in the drive", id)
	return nil
}

func (e *env) unsave(u account, id string) {
	e.t.Helper()
	e.must(call{method: "DELETE", path: "/api/v1/saves/" + id, token: u.token}, http.StatusNoContent)
}

func (e *env) pinFolder(u account, id string, pinned bool, want int) {
	e.t.Helper()
	method := "DELETE"
	if pinned {
		method = "PUT"
	}
	e.must(call{method: method, path: "/api/v1/saves/" + id + "/pin", token: u.token}, want)
}

// preview is the sheet that 获得资源 opens.
func (e *env) preview(u account, id string, want int) map[string]any {
	e.t.Helper()
	return e.must(call{method: "GET", path: "/api/v1/folders/" + id, token: u.token}, want)
}

func TestAC06_SavedFolderShowsLatestKolNaming(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser()
	id, _ := e.published(k, "v")
	e.save(u, id)
	kol := map[string]any{"id": k.id, "name": "KOL " + k.account, "avatar_url": nil}
	want := map[string]any{"folder_id": id, "name": "folder", "cover_url": nil, "kol": kol, "saved_at": at(e.now), "video_count": 1.0,
		"pinned": false, "has_update": false, "seen_at": at(e.now)}
	if s := e.saved(u, id); fmt.Sprint(s) != fmt.Sprint(want) {
		t.Fatalf("saved %v, want %v", s, want)
	}
	e.kolDo(k, "PATCH", "/posts/"+id, map[string]string{"folder_name": "新名字"}, http.StatusOK)
	e.kolDo(k, "PATCH", "/me", map[string]string{"name": "新KOL"}, http.StatusOK)
	e.exec(`UPDATE kols SET avatar_key = 'a1' WHERE id = ?`, k.id) // as the transcoder does with a new picture
	s := e.saved(u, id)
	if kol := s["kol"].(map[string]any); s["name"] != "新名字" || kol["name"] != "新KOL" || objectOf(kol["avatar_url"]) != "kols/"+k.id+"/a1.bin" {
		t.Fatalf("renamed: %v", s)
	}
}

func TestAC07_RepeatedSaveMovesToTop(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser()
	a, _ := e.published(k, "v")
	b, _ := e.published(k, "v")
	for i, id := range []string{a, b, a} {
		e.now = e.now.Add(time.Minute)
		e.save(u, id)
		s := e.list(u.token, "/api/v1/saves")
		if want := []string{a, b + "," + a, a + "," + b}[i]; ids(s, "folder_id") != want || s[0]["saved_at"] != at(e.now) {
			t.Fatalf("saves = %v, want %s", s, want)
		}
	}
	e.save(u, a) // again in the same second

	c, _ := e.published(k, "v")
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if st, out := e.trySave(u, c); st != http.StatusNoContent {
				t.Errorf("one of twenty saves at once = %d %v", st, out)
			}
		})
	}
	wg.Wait()
	if got := ids(e.list(u.token, "/api/v1/saves"), "folder_id"); got != c+","+a+","+b {
		t.Fatalf("saves = %s", got)
	}
}

func TestAC08_UnsaveAffectsOnlyThisUser(t *testing.T) {
	e := newEnv(t)
	a, b := e.createUser(), e.createUser()
	id, _ := e.published(e.newKol(), "v")
	e.save(a, id)
	e.save(b, id)
	e.unsave(a, id)
	e.unsave(a, id) // nothing to delete is no error
	if s := e.list(a.token, "/api/v1/saves"); len(s) != 0 {
		t.Fatalf("still there: %v", s)
	}
	e.saved(b, id)
	e.must(call{method: "DELETE", path: "/api/v1/saves/abc", token: a.token}, http.StatusNotFound)
}

func TestAC09_HiddenPostKeepsSaversAndBlocksNewSaves(t *testing.T) {
	e := newEnv(t)
	k, saver, other := e.newKol(), e.createUser(), e.createUser()
	e.setExpiry(saver.id, e.now.Add(time.Hour))
	id, videos := e.published(k, "v")
	e.save(saver, id)
	e.hide(k, id, true)
	expectM3u8(t, e.fetch(e.playURL(saver.token, videos[0])), 2)
	if got := ids(e.open(saver, id), "id"); got != videos[0] {
		t.Fatalf("a saver sees %s", got)
	}
	for _, never := range []string{id, e.kolFolder(k, "draft"), "999999999", "0"} {
		st, out := e.trySave(other, never)
		expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	}
	for _, bad := range []any{"", "abc", "-1", "1.5", nil} {
		e.refused(call{method: "POST", path: "/api/v1/saves", token: other.token, body: map[string]any{"folder_id": bad}}, "folder_id")
	}

	// Taken down it is gone for everybody, and back in its old place when it is online again.
	later, _ := e.published(k, "v")
	e.now = e.now.Add(time.Minute)
	e.save(saver, later)
	issued := e.playURL(saver.token, videos[0])
	e.takeDown(id)
	if got := ids(e.list(saver.token, "/api/v1/saves"), "folder_id"); got != later {
		t.Fatalf("taken down, the drive holds %s", got)
	}
	if got := e.open(saver, id); len(got) != 0 {
		t.Fatalf("taken down, it holds %v", got)
	}
	st, out := e.play(saver.token, videos[0])
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	expectHLSErr(t, e.fetch(issued), http.StatusNotFound, "NOT_FOUND")
	st, out = e.trySave(saver, id)
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	e.putBack(id)
	if got := ids(e.list(saver.token, "/api/v1/saves"), "folder_id"); got != later+","+id {
		t.Fatalf("put back, the drive holds %s", got)
	}
	expectM3u8(t, e.fetch(issued), 2)
}

func TestAC10_NewVideosShowForSavers(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser()
	id, videos := e.published(k, "one")
	e.save(u, id)
	e.now = e.now.Add(time.Minute)
	two := e.addVideo(k, id, "two", post.VideoFresh)
	e.addVideo(k, id, "failed", post.VideoFailed)
	e.pass(k, id)
	want := []map[string]any{
		{"id": videos[0], "title": "one", "duration_sec": 4.0, "cover_url": nil, "ready_at": at(e.now.Add(-time.Minute))},
		{"id": two, "title": "two", "duration_sec": 4.0, "cover_url": nil, "ready_at": at(e.now)},
	}
	if got := e.open(u, id); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("videos %v, want %v", got, want)
	}
	// Not saved is told like not there, so nobody finds out which folders exist.
	for _, id := range []string{id, "999999999", "abc"} {
		e.must(call{method: "GET", path: "/api/v1/saves/" + id + "/videos", token: e.createUser().token}, http.StatusNotFound)
	}
}

// A deleted video is gone for those who saved the folder too, with its files. The folder stays, even empty.
func TestAC11_DeletedVideoDisappearsForSavers(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser()
	id, videos := e.published(k, "v")
	v := videos[0]
	e.save(u, id)
	e.videos.Seed("videos/"+v+"/0.ts", []byte("ts"), e.now)
	e.static.Seed("covers/"+v+"/c.bin", []byte("cover"), e.now)
	e.kolDo(k, "DELETE", "/videos/"+v, nil, http.StatusNoContent)
	if s := e.saved(u, id); s["video_count"] != 0.0 || len(e.open(u, id)) != 0 {
		t.Fatalf("a saver sees %v", s)
	}
	st, out := e.play(u.token, v)
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	waitGone(t, func() []string { return append(e.videos.Keys("videos/"+v+"/"), e.static.Keys("covers/"+v+"/")...) })
	e.kolDo(k, "DELETE", "/videos/"+v, nil, http.StatusNotFound)
}

func TestAC51_FolderShownBeforeSaving(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser()
	id := e.kolFolder(k, "f")
	var order []string
	for i := range 21 {
		order = append(order, e.addVideo(k, id, fmt.Sprint(i), post.VideoFresh))
	}
	e.pass(k, id)
	slices.Reverse(order)
	notReady := e.addVideo(k, id, "in the works", post.VideoProcessing)
	e.kolDo(k, "PUT", "/posts/"+id+"/video-order", map[string]any{"video_ids": append([]string{notReady}, order...)}, http.StatusNoContent)
	sheet := e.preview(u, id, http.StatusOK)
	if kol := sheet["kol"].(map[string]any); kol["id"] != k.id || kol["name"] != "KOL "+k.account || sheet["price"] != nil || sheet["bought"] != false || sheet["count"] != 21.0 {
		t.Fatalf("sheet = %v", sheet)
	}
	var shown []string
	for _, v := range sheet["videos"].([]any) {
		shown = append(shown, v.(map[string]any)["id"].(string))
	}
	if !slices.Equal(shown, order[:20]) {
		t.Fatalf("videos %v, want the first 20 of %v", shown, order)
	}
	first := map[string]any{"id": order[0], "title": "20", "duration_sec": 4.0, "cover_url": nil, "ready_at": at(e.now)}
	if v := sheet["videos"].([]any)[0]; fmt.Sprint(v) != fmt.Sprint(first) {
		t.Fatalf("video %v, want %v", v, first)
	}
}

// What cannot be saved cannot be looked at either, by anybody but those who have saved it; and looking is not opening.
func TestRule_FolderPreview(t *testing.T) {
	e := newEnv(t)
	k, saver, other := e.newKol(), e.createUser(), e.createUser()
	id, _ := e.published(k, "v")
	e.save(saver, id)
	e.now = e.now.Add(time.Minute)
	e.addVideo(k, id, "new", post.VideoFresh)
	e.pass(k, id)
	draft, waiting, refused := e.kolFolder(k, "draft"), e.kolFolder(k, "waiting"), e.kolFolder(k, "refused")
	for _, sent := range []string{waiting, refused} {
		e.addVideo(k, sent, "v", post.VideoFresh)
		e.send(k, sent)
	}
	e.judge(refused, 0, nil)
	never := func(u account, folders ...string) {
		t.Helper()
		for _, id := range folders {
			e.preview(u, id, http.StatusNotFound)
			st, out := e.trySave(u, id)
			expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
		}
	}
	plain := e.plainPost(k, "text")
	e.pass(k, plain)
	never(other, draft, waiting, refused, plain, "999999999", "0")
	e.preview(other, "abc", http.StatusNotFound)

	e.hide(k, id, true)
	never(other, id)
	if sheet := e.preview(saver, id, http.StatusOK); sheet["count"] != 2.0 {
		t.Fatalf("a saver of a hidden post sees %v", sheet)
	}
	if s := e.saved(saver, id); s["has_update"] != true || s["seen_at"] != at(e.now.Add(-time.Minute)) {
		t.Fatalf("the preview has opened it: %v", s)
	}
	e.save(saver, id)
	e.hide(k, id, false)
	e.takeDown(id)
	never(other, id)
	never(saver, id)

	// A paid one shows what is in it only by its number, and once it is hidden only to those who have bought it.
	paid, _ := e.onSale(k, "v", "w")
	for u, bought := range map[account]bool{other: false, saver: true} {
		if bought {
			e.buy(u, paid)
		}
		if sheet := e.preview(u, paid, http.StatusOK); sheet["count"] != 2.0 || sheet["price"] != 50.0 || sheet["bought"] != bought || len(sheet["videos"].([]any)) != 0 {
			t.Fatalf("bought: %v, the sheet %v", bought, sheet)
		}
	}
	e.hide(k, paid, true)
	never(other, paid)
	e.preview(saver, paid, http.StatusOK)
	e.takeDown(paid)
	never(other, paid)
	never(saver, paid)

	// A folder that lost its videos is still there.
	empty, videos := e.published(k, "v")
	e.kolDo(k, "DELETE", "/videos/"+videos[0], nil, http.StatusNoContent)
	if sheet := e.preview(other, empty, http.StatusOK); sheet["count"] != 0.0 || len(sheet["videos"].([]any)) != 0 {
		t.Fatalf("empty folder = %v", sheet)
	}
	e.save(other, empty)
}

func TestAC53_PinnedFolders(t *testing.T) {
	e := newEnv(t)
	k, u, other := e.newKol(), e.createUser(), e.createUser()
	f, _ := e.published(k, "v")
	g, _ := e.published(k, "v")
	for _, id := range []string{f, g} {
		e.now = e.now.Add(time.Second)
		e.save(u, id)
		e.save(other, id)
	}
	for _, step := range []struct {
		id         string
		pinned     bool
		pinG, pinF bool
	}{{f, true, false, true}, {f, true, false, true}, {g, true, true, true}, {f, false, true, false}, {f, false, true, false}} {
		e.pinFolder(u, step.id, step.pinned, http.StatusNoContent)
		// The order is still that of saving: the page puts the pinned ones on top.
		s := e.list(u.token, "/api/v1/saves")
		if ids(s, "folder_id") != g+","+f || s[0]["pinned"] != step.pinG || s[1]["pinned"] != step.pinF {
			t.Fatalf("after %v: %v", step, s)
		}
	}
	if e.saved(other, g)["pinned"] != false {
		t.Fatal("pinned for another user too")
	}
	unsaved, _ := e.published(k, "v")
	for _, id := range []string{unsaved, "999999999", "abc"} {
		e.pinFolder(u, id, true, http.StatusNotFound)
		e.pinFolder(u, id, false, http.StatusNotFound)
	}
}

func TestAC54_UpdateMarkUntilOpened(t *testing.T) {
	e := newEnv(t)
	k, u, other := e.newKol(), e.createUser(), e.createUser()
	id, _ := e.published(k, "v")
	e.save(u, id)
	e.save(other, id)
	e.now = e.now.Add(time.Minute)
	e.addVideo(k, id, "new", post.VideoFresh)
	expect := func(when string, u account, want bool) {
		t.Helper()
		if s := e.saved(u, id); s["has_update"] != want {
			t.Fatalf("%s: %v", when, s)
		}
	}
	expect("not judged yet", u, false)
	e.pass(k, id)
	expect("passed", u, true)
	// A second page is no opening: the user may have come to it from the player, long after the first.
	e.list(u.token, "/api/v1/saves/"+id+"/videos?cursor="+httpx.Cursor("0", "0"))
	expect("another page read", u, true)
	e.open(u, id)
	expect("opened", u, false)
	expect("opened by another user", other, true)
}

// The page marks a video as new when it was ready after the folder was seen last, by the two times the API gives.
func TestAC55_NewVideosTellByTime(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser()
	id, videos := e.published(k, "old")
	e.kolDo(k, "DELETE", "/videos/"+videos[0], nil, http.StatusNoContent)
	e.save(u, id)
	if s := e.saved(u, id); s["seen_at"] != at(time.Unix(0, 0)) {
		t.Fatalf("saved without a video: %v", s)
	}
	news := func() string {
		t.Helper()
		seen, err := time.Parse(time.RFC3339Nano, e.saved(u, id)["seen_at"].(string))
		if err != nil {
			t.Fatal(err)
		}
		var titles []string
		for _, v := range e.open(u, id) {
			ready, err := time.Parse(time.RFC3339Nano, v["ready_at"].(string))
			if err != nil {
				t.Fatal(err)
			}
			if ready.After(seen) {
				titles = append(titles, v["title"].(string))
			}
		}
		return strings.Join(titles, " ")
	}
	add := func(title string) {
		t.Helper()
		e.now = e.now.Add(time.Minute)
		e.addVideo(k, id, title, post.VideoFresh)
		e.pass(k, id)
	}
	add("a")
	if got := news(); got != "a" {
		t.Fatalf("new: %q", got)
	}
	add("b")
	add("c")
	if got := news(); got != "b c" {
		t.Fatalf("new since: %q", got)
	}
	if got := news(); got != "" {
		t.Fatalf("still new: %q", got)
	}
}

func TestRule_RepeatSaveKeepsPinAndUpdate(t *testing.T) {
	e := newEnv(t)
	k, u, other := e.newKol(), e.createUser(), e.createUser()
	id, _ := e.published(k, "v")
	e.save(u, id)
	e.save(other, id)
	e.pinFolder(u, id, true, http.StatusNoContent)
	e.now = e.now.Add(time.Minute)
	e.addVideo(k, id, "new", post.VideoFresh)
	e.pass(k, id)
	before, others := e.saved(u, id), e.saved(other, id)
	e.now = e.now.Add(time.Minute)
	e.save(u, id)
	before["saved_at"] = at(e.now)
	if s := e.saved(u, id); s["pinned"] != true || s["has_update"] != true || fmt.Sprint(s) != fmt.Sprint(before) {
		t.Fatalf("saved again: %v, want %v", s, before)
	}
	if s := e.saved(other, id); fmt.Sprint(s) != fmt.Sprint(others) {
		t.Fatalf("saved again by another user: %v, before %v", s, others)
	}
	e.unsave(u, id)
	e.save(u, id)
	if s := e.saved(u, id); s["pinned"] != false || s["has_update"] != false || s["seen_at"] != at(e.now.Add(-time.Minute)) {
		t.Fatalf("deleted and saved: %v", s)
	}
}

// with is a GET with this in its query; "" takes it out.
func (c call) with(key, value string) call {
	c.method, c.path = "GET", setQuery(c.path, key, value)
	return c
}

// walk reads a list to its end, so many items to a page.
func (e *env) walk(c call, limit int) []map[string]any {
	e.t.Helper()
	out := []map[string]any{}
	for {
		page := e.must(c.with("limit", fmt.Sprint(limit)), http.StatusOK)
		if len(items(page)) > limit || page["next_cursor"] != nil && len(items(page)) < limit {
			e.t.Fatalf("%s: a page of %d for a limit of %d, next %v", c.path, len(items(page)), limit, page["next_cursor"])
		}
		out = append(out, items(page)...)
		if page["next_cursor"] == nil {
			return out
		}
		if len(out) > 10000 {
			e.t.Fatalf("%s has no end", c.path)
		}
		c = c.with("cursor", page["next_cursor"].(string))
	}
}

// Every list is the same whatever the size of its pages, and whether or not what it is sorted by is the same for some.
func TestRule_Pagination(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser()
	discover := e.discoverToken(u)
	e.follow(u, k)
	reviewer, boss := e.anyReviewer(), e.newStaff("admin")
	var posts, drafts, videos []string
	for i := range 5 {
		id, vs := e.published(k, "a", "b", "c", "d", "e")
		e.save(u, id)
		posts, drafts, videos = append([]string{id}, posts...), append([]string{e.kolFolder(k, "draft")}, drafts...), vs
		if i%2 == 1 {
			e.now = e.now.Add(time.Second) // the first two are of the same time, the next two, and the last
		}
	}
	e.exec(`UPDATE videos SET position = 0 WHERE post_id = ? AND title IN ('a', 'b', 'c')`, posts[0]) // as before v1.5: the id decides
	seller := e.newKol()
	var paid, files []string
	for i := range 5 {
		id, vs := e.onSale(seller, "a", "b", "c", "d", "e")
		e.buy(u, id)
		paid, files = append([]string{id}, paid...), vs
		if i%2 == 1 {
			e.now = e.now.Add(time.Second)
		}
	}
	e.exec(`UPDATE posts SET shelf = 1 WHERE id IN (?, ?, ?)`, paid[2], paid[3], paid[4])
	rows := func(from string) string {
		return e.text(`SELECT /*+ SET_VAR(group_concat_max_len = 1000000) */ GROUP_CONCAT(id ORDER BY id DESC) FROM ` + from)
	}
	const tooLate, tooEarly = "253402300800000000", "-1" // 10000-01-01 and before 1970: no DATETIME holds them, and the driver would fail
	const byID, byPlace, byTime, byPin, byShelf = "id", "place and id", "time and id", "pin, time and id", "shelf and id"
	wrong := map[string][]string{
		byID:    {"x", "-1", "1 1"},
		byPlace: {"1", "x 1", "1 x", "4294967296 1", "1 1 1"},
		byTime:  {"1", "x 1", "1 x", tooLate + " 1", tooEarly + " 1", "1 1 1"},
		byPin:   {"1 1", "x 1 1", "1 1 x", "-1 1 1", "0 " + tooLate + " 1", "0 " + tooEarly + " 1"},
		byShelf: {"1", "x 1", "1 x", "-1 1", "1 1 1"},
	}
	for _, c := range []struct {
		call
		key, want, cursor string
	}{
		{call{path: "/api/v1/saves", token: u.token}, "folder_id", strings.Join(posts, ","), byTime},
		{call{path: "/api/v1/saves/" + posts[0] + "/videos", token: u.token}, "id", strings.Join(videos, ","), byPlace},
		{call{path: "/api/v1/purchases", token: u.token}, "folder_id", strings.Join(paid, ","), byTime},
		{call{path: "/api/v1/purchases/" + paid[0] + "/videos", token: u.token}, "id", strings.Join(files, ","), byPlace},
		{call{path: "/api/v1/feed?kol_id=" + k.id, host: findHost}, "id", strings.Join(posts, ","), byPin},
		{call{path: "/api/v1/feed?kind=resource&kol_id=" + k.id, host: findHost}, "id", strings.Join(posts, ","), byPin},
		{call{path: "/api/v1/feed?kind=paid&kol_id=" + seller.id, host: findHost}, "id", strings.Join(paid, ","), byShelf},
		{call{path: "/api/v1/feed?following=1", host: findHost, token: discover}, "id", strings.Join(posts, ","), byTime},
		{call{path: "/api/v1/kol/posts?list=published", token: k.token}, "id", strings.Join(posts, ","), byTime},
		{call{path: "/api/v1/kol/posts?list=draft", token: k.token}, "id", strings.Join(drafts, ","), byTime},
		{call{path: "/api/v1/kol/posts/" + posts[0] + "/videos", token: k.token}, "id", strings.Join(videos, ","), byPlace},
		{call{path: "/api/v1/review/verdicts?q=" + k.account, token: reviewer.token}, "post_id", strings.Join(posts, ","), byID},
		{call{path: "/api/v1/review/live", token: reviewer.token}, "id", ids(e.feed("", ""), "id"), byTime},
		{call{path: "/api/v1/admin/kols", token: boss.token}, "id", rows(`kols`), byID},
		{call{path: "/api/v1/admin/reviewers", token: boss.token}, "id", rows(`staff WHERE NOT admin`), byID},
		{call{path: "/api/v1/admin/log", token: boss.token}, "id", rows(`logs`), byID},
	} {
		for _, limit := range []int{2, 5, 100} {
			if got := ids(e.walk(c.call, limit), c.key); got != c.want {
				t.Errorf("%s, %d to a page:\n%s, want\n%s", c.path, limit, got, c.want)
			}
		}
		if n, all := len(items(e.must(c.with("limit", "99999999999999999999"), http.StatusOK))), strings.Count(c.want, ",")+1; n != min(all, 100) {
			t.Errorf("%s: %d of %d items for no end of a limit", c.path, n, all)
		}
		for _, limit := range []string{"0", "-1", "x"} {
			e.refused(c.with("limit", limit), "limit")
		}
		e.refused(c.with("cursor", "!!"), "cursor")
		for _, fields := range wrong[c.cursor] {
			e.refused(c.with("cursor", httpx.Cursor(strings.Split(fields, " ")...)), "cursor")
		}
	}
}
