package main

import (
	"bytes"
	"context"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
)

// v1.5: video covers (AC 38), the KOL's video order (AC 39) and SavedFolder.video_count.

func (e *env) coverToken(k kolAccount, videoID string) string {
	e.t.Helper()
	return e.kolDo(k, "POST", "/videos/"+videoID+"/cover-upload", nil, http.StatusOK)["upload"].(map[string]any)["token"].(string)
}

// savedFolderOf returns a KOL folder whose text post is published, saved by a new user.
func (e *env) savedFolderOf(k kolAccount) (string, account) {
	e.t.Helper()
	f := e.kolFolder(k, "series")
	e.kolPost(k, f, "t", 0, 0)
	u := e.createUser()
	if st, out := e.save(u.token, f); st != http.StatusNoContent {
		e.t.Fatalf("save = %d %v", st, out)
	}
	return f, u
}

// coverOf is the cover_url of video id in a list, and whether the video is in it.
func coverOf(items []map[string]any, id string) (any, bool) {
	for _, it := range items {
		if it["id"] == id {
			return it["cover_url"], true
		}
	}
	return nil, false
}

// AC38: a cover the KOL uploads shows in the back office and for savers; a video without one has
// cover_url null (the drive shows a placeholder card). Covers are exactly 960x540 whatever the source's
// shape or size, without metadata, and any video status takes one.
func TestAC38_KolCoverShowsForSavers(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	f, u := we.savedFolderOf(k)
	withCover, without := we.addPlayableVideo(f, 1), we.addPlayableVideo(f, 1)
	uploading, _ := we.kolVideo(k, f, 10)

	for _, c := range []struct {
		name string
		img  []byte
	}{
		{"portrait", withExif(t, makeImage(t, "portrait.jpg", 1080, 1920), exifDescription, "GPS-SECRET")},
		{"small 4:3", makeImage(t, "small.png", 64, 48)},
		{"wide", makeImage(t, "wide.png", 3000, 1000)},
	} {
		if w := we.upload(we.coverToken(k, withCover), c.img); w.Code != http.StatusNoContent {
			t.Fatalf("%s cover = %d %s", c.name, w.Code, w.Body)
		}
		url, _ := coverOf(we.list(u.token, "/api/v1/saves/"+f+"/videos"), withCover)
		s, _ := url.(string)
		obj, ok := strings.CutPrefix(s, "https://"+staticHost+"/")
		if !ok || !strings.HasPrefix(obj, "covers/"+withCover+"/") {
			t.Fatalf("%s: saver sees cover_url %v", c.name, url)
		}
		img := we.public.Get(obj)
		if w, h := imageSize(t, img); w != 960 || h != 540 {
			t.Fatalf("%s cover stored as %dx%d, want 960x540", c.name, w, h)
		}
		if bytes.Contains(img, []byte("GPS-SECRET")) {
			t.Fatalf("%s cover keeps the source's EXIF", c.name)
		}
		if kolURL, _ := coverOf(we.list(k.token, "/api/v1/kol/folders/"+f+"/videos"), withCover); kolURL != url {
			t.Fatalf("%s: back office shows %v, saver %v", c.name, kolURL, url)
		}
	}
	if url, ok := coverOf(we.list(u.token, "/api/v1/saves/"+f+"/videos"), without); !ok || url != nil {
		t.Fatalf("video without a cover: cover_url %v (listed %v), want null", url, ok)
	}

	// A video still uploading takes a cover too.
	if w := we.upload(we.coverToken(k, uploading), makeImage(t, "c.png", 32, 32)); w.Code != http.StatusNoContent {
		t.Fatalf("cover of an uploading video = %d %s", w.Code, w.Body)
	}
	if url, _ := coverOf(we.list(k.token, "/api/v1/kol/folders/"+f+"/videos"), uploading); url == nil {
		t.Fatal("uploading video shows no cover")
	}

	// The token allows 20MB, and only whitelisted images; a refused file leaves the cover as it was.
	before, _ := coverOf(we.list(k.token, "/api/v1/kol/folders/"+f+"/videos"), withCover)
	if w := we.create(we.coverToken(k, withCover), 20<<20); w.Code != http.StatusCreated {
		t.Fatalf("20MB cover create = %d %s", w.Code, w.Body)
	}
	expectTusErr(t, we.create(we.coverToken(k, withCover), 20<<20+1), http.StatusRequestEntityTooLarge, "MEDIA_INVALID")
	mp4, _ := samples(t)
	expectTusErr(t, we.upload(we.coverToken(k, withCover), mp4), http.StatusUnsupportedMediaType, "MEDIA_INVALID")
	// Enlarged to fill 960x540 it would be 5.4 billion px; refused before vips scales it.
	start := time.Now()
	expectTusErr(t, we.upload(we.coverToken(k, withCover), makeImage(t, "thin.png", 20000, 2)), http.StatusUnprocessableEntity, "MEDIA_INVALID")
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("thin cover refused after %v", d)
	}
	if after, _ := coverOf(we.list(k.token, "/api/v1/kol/folders/"+f+"/videos"), withCover); after != before {
		t.Fatalf("refused cover changed cover_url from %v to %v", before, after)
	}

	// A token outlives its video: once the video is deleted the upload is refused at creation.
	gone := we.addPlayableVideo(f, 1)
	token := we.coverToken(k, gone)
	we.kolDo(k, "DELETE", "/videos/"+gone, nil, http.StatusNoContent)
	expectTusErr(t, we.create(token, 10), http.StatusNotFound, "NOT_FOUND")
}

// TestRule_CoverObjectsFollowVideo: replacing a cover removes the old file; a video deleted while its
// cover is being stored ends with no cover file (the store finds no row and removes what it stored); and
// deleting a video or its folder removes its covers.
func TestRule_CoverObjectsFollowVideo(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	f := we.kolFolder(k, "f")
	v, _ := we.kolVideo(k, f, 10)
	img := makeImage(t, "c.png", 32, 18)
	for range 2 {
		if w := we.upload(we.coverToken(k, v), img); w.Code != http.StatusNoContent {
			t.Fatalf("cover = %d %s", w.Code, w.Body)
		}
	}
	url, _ := coverOf(we.list(k.token, "/api/v1/kol/folders/"+f+"/videos"), v)
	if keys := we.public.Keys(media.CoverPrefix(we.parseUint(v))); fmt.Sprint(keys) != fmt.Sprint([]string{strings.TrimPrefix(url.(string), "https://"+staticHost+"/")}) {
		t.Fatalf("covers stored %v, want only the current %v", keys, url)
	}

	// Deleted between storing the file and switching the row to it.
	gone, _ := we.kolVideo(k, f, 10)
	tok := we.coverToken(k, gone)
	we.db.setFault(func(query string, _ []driver.NamedValue) (bool, error) {
		if strings.HasPrefix(query, "SELECT cover_key FROM videos") {
			we.exec(`DELETE FROM videos WHERE id = ?`, gone)
		}
		return true, nil
	})
	expectTusErr(t, we.upload(tok, img), http.StatusNotFound, "NOT_FOUND")
	we.db.setFault(nil)
	if keys := we.public.Keys(media.CoverPrefix(we.parseUint(gone))); len(keys) != 0 {
		t.Fatalf("cover of a deleted video left behind: %v", keys)
	}

	we.kolDo(k, "DELETE", "/videos/"+v, nil, http.StatusNoContent)
	we.waitNoPublic(media.CoverPrefix(we.parseUint(v)))

	v2, _ := we.kolVideo(k, f, 10)
	if w := we.upload(we.coverToken(k, v2), img); w.Code != http.StatusNoContent {
		t.Fatalf("cover = %d %s", w.Code, w.Body)
	}
	we.kolDo(k, "DELETE", "/folders/"+f, nil, http.StatusNoContent)
	we.waitNoPublic(media.CoverPrefix(we.parseUint(v2)))
}

// The daily sweep removes old cover files that are not their video's current cover, including those of
// videos that are gone, and keeps the current one.
func TestRule_DailyCleanupCovers(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	f := we.kolFolder(k, "f")
	v, _ := we.kolVideo(k, f, 10)
	vid := we.parseUint(v)
	we.exec(`UPDATE videos SET cover_key = 'current' WHERE id = ?`, v)
	old := we.now.Add(-48 * time.Hour)
	we.public.Seed(media.CoverObject(vid, "current"), []byte("x"), old)
	we.public.Seed(media.CoverObject(vid, "replaced"), []byte("x"), old)
	we.public.Seed(media.CoverObject(997_000_001, "gone"), []byte("x"), old)
	we.public.Seed(media.CoverObject(997_000_002, "young"), []byte("x"), we.now.Add(-time.Hour))
	we.public.Seed("covers/not-a-video/x.webp", []byte("x"), old) // not ours to judge: left alone
	we.w.Cleanup(context.Background())
	want := []string{media.CoverObject(vid, "current"), media.CoverObject(997_000_002, "young"), "covers/not-a-video/x.webp"}
	if keys := we.public.Keys("covers/"); fmt.Sprint(sortedCopy(keys)) != fmt.Sprint(sortedCopy(want)) {
		t.Fatalf("covers after sweep: %v, want %v", keys, want)
	}

	// Covers count towards the cap: above 1000 orphans nothing is deleted at all.
	for i := range 1001 {
		we.public.Seed(media.CoverObject(997_000_003, fmt.Sprint("k", i)), []byte("x"), old)
	}
	we.w.Cleanup(context.Background())
	if got := len(we.public.Keys(media.CoverPrefix(997_000_003))); got != 1001 {
		t.Fatalf("sweep over the cap deleted %d covers", 1001-got)
	}
}

func (e *env) setOrder(k kolAccount, folderID string, ids ...string) (int, map[string]any) {
	e.t.Helper()
	if ids == nil {
		ids = []string{} // [], not null
	}
	return e.do(call{method: "PUT", path: "/api/v1/kol/folders/" + folderID + "/video-order", token: k.token,
		body: map[string]any{"video_ids": ids}})
}

// AC39: the KOL's order is kept and is the order savers see; new videos go last. Videos from before v1.5
// (position 0) keep their old order, by id. Paging follows the order.
func TestAC39_KolOrderShowsForSavers(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	f, u := e.savedFolderOf(k)
	// Two rows as the migration leaves them, then two created through the API.
	legacy1, legacy2 := e.addVideo(f, "legacy 1", 3), e.addVideo(f, "legacy 2", 3)
	a, _ := e.kolVideo(k, f, 1)
	b, _ := e.kolVideo(k, f, 1)
	kolList := func() string { return ids(e.list(k.token, "/api/v1/kol/folders/"+f+"/videos"), "id") }
	if got, want := kolList(), strings.Join([]string{legacy1, legacy2, a, b}, ","); got != want {
		t.Fatalf("before any reorder: %s, want %s", got, want)
	}
	// One item per page walks a list in order.
	walk := func(token, path string) string {
		var got []string
		cursor := ""
		for range 10 {
			st, out := e.do(call{method: "GET", path: path + "?limit=1" + cursor, token: token})
			if st != http.StatusOK {
				t.Fatalf("GET %s = %d %v", path, st, out)
			}
			for _, it := range out["items"].([]any) {
				got = append(got, it.(map[string]any)["id"].(string))
			}
			next, _ := out["next_cursor"].(string)
			if next == "" {
				break
			}
			cursor = "&cursor=" + next
		}
		return strings.Join(got, ",")
	}
	// The two legacy rows tie on position 0: a page boundary between them must fall back to id.
	if got, want := walk(k.token, "/api/v1/kol/folders/"+f+"/videos"), strings.Join([]string{legacy1, legacy2, a, b}, ","); got != want {
		t.Fatalf("back office pages before any reorder %s, want %s", got, want)
	}
	if got, want := walk(u.token, "/api/v1/saves/"+f+"/videos"), strings.Join([]string{legacy1, legacy2}, ","); got != want {
		t.Fatalf("saver's pages before any reorder %s, want %s", got, want)
	}

	if st, out := e.setOrder(k, f, b, legacy2, a, legacy1); st != http.StatusNoContent {
		t.Fatalf("set order = %d %v", st, out)
	}
	if got, want := kolList(), strings.Join([]string{b, legacy2, a, legacy1}, ","); got != want {
		t.Fatalf("back office order %s, want %s", got, want)
	}
	// Another folder's order is its own: reordering this one leaves it as it was.
	other := e.kolFolder(k, "other")
	x, _ := e.kolVideo(k, other, 1)
	y, _ := e.kolVideo(k, other, 1)
	if st, out := e.setOrder(k, other, y, x); st != http.StatusNoContent {
		t.Fatalf("set other order = %d %v", st, out)
	}
	if st, out := e.setOrder(k, f, b, legacy2, a, legacy1); st != http.StatusNoContent {
		t.Fatalf("set order again = %d %v", st, out)
	}
	if got, want := ids(e.list(k.token, "/api/v1/kol/folders/"+other+"/videos"), "id"), y+","+x; got != want {
		t.Fatalf("other folder's order %s after this one was reordered, want %s", got, want)
	}
	// Savers see playable videos only, in the same order.
	e.exec(`UPDATE videos SET status = 3, ready_at = ? WHERE id = ?`, e.now, b)
	if got, want := ids(e.list(u.token, "/api/v1/saves/"+f+"/videos"), "id"), strings.Join([]string{b, legacy2, legacy1}, ","); got != want {
		t.Fatalf("saver's order %s, want %s", got, want)
	}

	c, _ := e.kolVideo(k, f, 1)
	if got, want := kolList(), strings.Join([]string{b, legacy2, a, legacy1, c}, ","); got != want {
		t.Fatalf("new video not last: %s, want %s", got, want)
	}

	if got, want := walk(k.token, "/api/v1/kol/folders/"+f+"/videos"), strings.Join([]string{b, legacy2, a, legacy1, c}, ","); got != want {
		t.Fatalf("back office pages %s, want %s", got, want)
	}
	if got, want := walk(u.token, "/api/v1/saves/"+f+"/videos"), strings.Join([]string{b, legacy2, legacy1}, ","); got != want {
		t.Fatalf("saver's pages %s, want %s", got, want)
	}
	for _, bad := range []string{httpx.Cursor("1"), httpx.Cursor("x", "1"), httpx.Cursor("4294967296", "1")} {
		for _, path := range []string{"/api/v1/saves/" + f + "/videos", "/api/v1/kol/folders/" + f + "/videos"} {
			token := u.token
			if strings.HasPrefix(path, "/api/v1/kol/") {
				token = k.token
			}
			st, out := e.do(call{method: "GET", path: path + "?cursor=" + bad, token: token})
			expectErr(t, st, out, http.StatusBadRequest, "INVALID_ARGUMENT")
		}
	}
}

// TestRule_VideoOrderMustMatchFolder: an order that is not exactly the folder's videos, each once, is a
// stale list: INVALID_STATE and nothing changes. A body that is not a list of ids is INVALID_ARGUMENT;
// another KOL's folder is NOT_FOUND.
func TestRule_VideoOrderMustMatchFolder(t *testing.T) {
	e := newEnv(t)
	k, other := e.newKol(), e.newKol()
	f := e.kolFolder(k, "f")
	v1, _ := e.kolVideo(k, f, 1)
	v2, _ := e.kolVideo(k, f, 1)
	elsewhere, _ := e.kolVideo(k, e.kolFolder(k, "g"), 1)
	order := func() string { return ids(e.list(k.token, "/api/v1/kol/folders/"+f+"/videos"), "id") }
	want := order()

	for name, list := range map[string][]string{
		"missing one":      {v2},
		"duplicate":        {v2, v2},
		"duplicate, extra": {v2, v1, v1},
		"another folder's": {v2, elsewhere},
		"unknown id":       {v2, v1, "999999999"},
		"empty":            {},
	} {
		st, out := e.setOrder(k, f, list...)
		expectErr(t, st, out, http.StatusConflict, "INVALID_STATE")
		if got := order(); got != want {
			t.Fatalf("%s: order changed to %s", name, got)
		}
	}
	for _, body := range []string{`{}`, `{"video_ids":null}`, `{"video_ids":"1,2"}`, `{"video_ids":[1,2]}`, `{"video_ids":["1",null]}`, `{"video_ids":["1","x"]}`, `{"video_ids":["-1"]}`, `{"video_ids":{"a":"1"}}`} {
		st, out := e.do(call{method: "PUT", path: "/api/v1/kol/folders/" + f + "/video-order", token: k.token, body: json.RawMessage(body)})
		expectErr(t, st, out, http.StatusBadRequest, "INVALID_ARGUMENT")
		if field := out["error"].(map[string]any)["field"]; field != "video_ids" {
			t.Fatalf("%s: field %v", body, field)
		}
	}
	st, out := e.do(call{method: "PUT", path: "/api/v1/kol/folders/" + f + "/video-order", token: other.token,
		body: map[string]any{"video_ids": []string{v2, v1}}})
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	if got := order(); got != want {
		t.Fatalf("another KOL changed the order to %s", got)
	}

	// An empty folder's order is the empty list.
	if st, out := e.setOrder(k, e.kolFolder(k, "empty")); st != http.StatusNoContent {
		t.Fatalf("empty folder = %d %v", st, out)
	}
}

// The order fits 32KB, like a new post: about 2500 videos of 10-digit ids.
func TestRule_VideoOrderBodyLimit(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	f := e.kolFolder(k, "f")
	big := make([]string, 2600)
	for i := range big {
		big[i] = fmt.Sprint(9_000_000_000 + i)
	}
	st, out := e.setOrder(k, f, big...) // ~36KB
	expectErr(t, st, out, http.StatusBadRequest, "INVALID_ARGUMENT")
	if out["error"].(map[string]any)["field"] != "body" {
		t.Fatalf("over 32KB: %v, want field body", out)
	}
	st, out = e.setOrder(k, f, big[:2500]...) // ~32KB - fits, and is a stale list
	expectErr(t, st, out, http.StatusConflict, "INVALID_STATE")
}

// video_count counts a saved folder's playable videos only, live.
func TestRule_SavedFolderVideoCount(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	f, u := e.savedFolderOf(k)
	empty, _ := e.savedFolderOf(k)
	e.save(u.token, empty)
	count := func(folderID string) any {
		for _, s := range e.list(u.token, "/api/v1/saves") {
			if s["folder_id"] == folderID {
				return s["video_count"]
			}
		}
		t.Fatalf("folder %s not listed", folderID)
		return nil
	}
	for _, st := range []int{1, 2, 3, 3, 4} {
		e.addVideo(f, "v", st)
	}
	if n := count(f); n != 2.0 {
		t.Fatalf("video_count = %v, want 2 (playable only)", n)
	}
	if n := count(empty); n != 0.0 {
		t.Fatalf("empty folder video_count = %v, want 0", n)
	}
	e.addVideo(f, "v", 3)
	if n, listed := count(f), len(e.list(u.token, "/api/v1/saves/"+f+"/videos?limit=100")); n != 3.0 || listed != 3 {
		t.Fatalf("video_count = %v, listed %d, want 3 and 3", n, listed)
	}
}

// TestRule_VideoOrderNoDeadlock: reordering a folder runs alongside the transcoder's status updates on the
// same videos and another KOL reordering and adding videos in the neighbouring folder, without a
// deadlock (which MySQL resolves by failing one side: a 500 for the KOL, or a lost transcoder update).
// Locking the folder's rows through the folder index deadlocked with the neighbour (gap locks shared
// with the next folder). The daily expiry is not a competitor here: TestRule_DailyExpiryLocksOneRowAtATime
// pins that it holds one row at a time, and TestRule_VideoOrderLocksOnlyItsRows that the reorder holds
// only the folder's own rows, by primary key, no gaps.
func TestRule_VideoOrderNoDeadlock(t *testing.T) {
	e := newEnv(t)
	k, k2 := e.newKol(), e.newKol()
	f := e.kolFolder(k, "f")
	f2 := e.kolFolder(k2, "next")
	videos := func(k kolAccount, f string, n int) []string {
		var out []string
		for range n {
			v, _ := e.kolVideo(k, f, 1)
			out = append(out, v)
		}
		return out
	}
	mine, next := videos(k, f, 30), videos(k2, f2, 12)
	reversed := func(list []string) []string {
		out := make([]string, len(list))
		for i, id := range list {
			out[len(list)-1-i] = id
		}
		return out
	}
	setOrder := func(k kolAccount, f string, list []string) *httptest.ResponseRecorder {
		return e.raw(call{method: "PUT", path: "/api/v1/kol/folders/" + f + "/video-order", token: k.token,
			body: map[string]any{"video_ids": list}})
	}
	var failed atomic.Int64
	var mu sync.Mutex
	var errs []string
	fail := func(what string, err any) {
		if failed.Add(1) <= 3 {
			mu.Lock()
			errs = append(errs, fmt.Sprint(what, ": ", err))
			mu.Unlock()
		}
	}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	loop := func(body func(i int)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; ; i++ {
				select {
				case <-stop:
					return
				default:
				}
				body(i)
			}
		}()
	}
	for w := range 4 { // the transcoder: conditional status updates by id
		loop(func(i int) {
			id := mine[(w+i)*7%len(mine)]
			for _, st := range [][2]int{{1, 2}, {2, 1}} {
				if _, err := testDB.Exec(`UPDATE videos SET status = ? WHERE id = ? AND status = ?`, st[1], id, st[0]); err != nil {
					fail("status update", err)
				}
			}
		})
	}
	loop(func(i int) { // the neighbouring folder: reorders, and now and then a new video
		order := next
		if i%2 == 1 {
			order = reversed(next)
		}
		if w := setOrder(k2, f2, order); w.Code != http.StatusNoContent && w.Code != http.StatusConflict {
			fail("neighbour reorder", w.Body)
		}
		if i%20 == 0 {
			if w := e.raw(call{method: "POST", path: "/api/v1/kol/folders/" + f2 + "/videos", token: k2.token,
				body: map[string]any{"title": "t", "size_bytes": 1}}); w.Code != http.StatusCreated {
				fail("neighbour create", w.Body)
			}
			next = strings.Split(ids(e.list(k2.token, "/api/v1/kol/folders/"+f2+"/videos?limit=100"), "id"), ",")
		}
	})
	for i := range 200 {
		order := mine
		if i%2 == 1 {
			order = reversed(mine)
		}
		if w := setOrder(k, f, order); w.Code != http.StatusNoContent {
			fail("reorder", w.Body)
		}
	}
	close(stop)
	wg.Wait()
	if n := failed.Load(); n != 0 {
		t.Fatalf("%d writes failed while the folder was reordered, e.g. %v", n, errs)
	}
}

// TestRule_DeleteFolderNoDeadlockWithTranscoder: deleting a folder locks its videos through the folder
// index while the transcoder updates their statuses by id. That is why status stays out of the folder
// index (videos table): with it there, every status update also changed that index and the two
// deadlocked.
func TestRule_DeleteFolderNoDeadlockWithTranscoder(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	var failed atomic.Int64
	var first atomic.Value
	for range 30 {
		f := e.kolFolder(k, "f")
		var vids []string
		for range 10 {
			v, _ := e.kolVideo(k, f, 1)
			vids = append(vids, v)
		}
		stop := make(chan struct{})
		var wg sync.WaitGroup
		for w := range 4 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := w; ; i++ {
					select {
					case <-stop:
						return
					default:
					}
					id := vids[i*3%len(vids)]
					for _, st := range [][2]int{{1, 2}, {2, 1}} {
						if _, err := testDB.Exec(`UPDATE videos SET status = ? WHERE id = ? AND status = ?`, st[1], id, st[0]); err != nil {
							failed.Add(1)
							first.CompareAndSwap(nil, err.Error())
						}
					}
				}
			}()
		}
		time.Sleep(5 * time.Millisecond)
		w := e.raw(call{method: "DELETE", path: "/api/v1/kol/folders/" + f, token: k.token})
		close(stop)
		wg.Wait()
		if w.Code != http.StatusNoContent {
			t.Fatalf("delete folder = %d %s", w.Code, w.Body)
		}
	}
	if n := failed.Load(); n != 0 {
		t.Fatalf("%d status updates failed while folders were deleted, e.g. %v", n, first.Load())
	}
}

// TestRule_VideoOrderLocksOnlyItsRows: reordering a folder locks exactly its own videos' rows, by
// primary key and without gaps, whatever plan MySQL would pick on its own (in a small table it scans the
// whole primary key, locking every folder's videos). The reorder is stopped on the folder's last video,
// which another transaction holds, and the locks it holds by then are read from performance_schema.
func TestRule_VideoOrderLocksOnlyItsRows(t *testing.T) {
	e := newEnv(t)
	k, k2 := e.newKol(), e.newKol()
	f, f2 := e.kolFolder(k, "mine"), e.kolFolder(k2, "other")
	var mine []string
	for range 30 {
		v, _ := e.kolVideo(k, f, 1)
		mine = append(mine, v)
		e.kolVideo(k2, f2, 1) // ids interleave with the other folder's
	}
	e.exec(`ANALYZE TABLE videos`)
	tx, err := testDB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`SELECT id FROM videos WHERE id = ? FOR UPDATE`, mine[len(mine)-1]); err != nil {
		t.Fatal(err)
	}
	var holder uint64
	if err := tx.QueryRow(`SELECT trx_id FROM information_schema.innodb_trx WHERE trx_mysql_thread_id = CONNECTION_ID()`).Scan(&holder); err != nil {
		t.Fatal(err)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		done <- e.raw(call{method: "PUT", path: "/api/v1/kol/folders/" + f + "/video-order", token: k.token,
			body: map[string]any{"video_ids": mine}})
	}()
	for start := time.Now(); ; time.Sleep(10 * time.Millisecond) {
		var waiting int
		if err := testDB.QueryRow(`SELECT COUNT(*) FROM performance_schema.data_locks
			WHERE object_name = 'videos' AND lock_status = 'WAITING'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting > 0 {
			break
		}
		if time.Since(start) > 5*time.Second {
			t.Fatal("the reorder never waited for the held video")
		}
	}
	own := map[string]bool{}
	for _, id := range mine {
		own[id] = true
	}
	rows, err := testDB.Query(`SELECT COALESCE(index_name, ''), lock_mode, COALESCE(lock_data, '') FROM performance_schema.data_locks
		WHERE object_name = 'videos' AND lock_type = 'RECORD' AND engine_transaction_id <> ?`, holder)
	if err != nil {
		t.Fatal(err)
	}
	var bad []string
	for rows.Next() {
		var index, mode, data string
		if err := rows.Scan(&index, &mode, &data); err != nil {
			t.Fatal(err)
		}
		// The supremum of a page is locked when a listed id is the first of the next page; ids only grow,
		// so no insert ever waits on it.
		if index == "PRIMARY" && data == "supremum pseudo-record" {
			continue
		}
		if index != "PRIMARY" || !own[data] || !strings.Contains(mode, "REC_NOT_GAP") {
			bad = append(bad, fmt.Sprintf("%s %s %s", index, mode, data))
		}
	}
	rows.Close()
	tx.Rollback()
	if w := <-done; w.Code != http.StatusNoContent {
		t.Fatalf("reorder = %d %s", w.Code, w.Body)
	}
	if len(bad) > 0 {
		t.Fatalf("the reorder locked %d rows or ranges beyond its folder's videos, e.g. %v", len(bad), bad[:min(len(bad), 5)])
	}
}
