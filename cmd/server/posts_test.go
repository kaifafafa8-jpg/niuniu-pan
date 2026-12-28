package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/sign"
)

// M5 posts: the KOL back-office API and, with the real transcoder, the media state machine.

// kolPost creates a folder with its post through the API and returns the post, whose id is the folder's, and its upload
// tokens.
func (e *env) kolPost(k kolAccount, folder, text string, mediaType, count int) (map[string]any, []string) {
	e.t.Helper()
	out := e.kolDo(k, "POST", "/posts", map[string]any{"folder_name": folder, "text": text, "media_type": mediaType, "media_count": count}, http.StatusCreated)
	var tokens []string
	for _, u := range out["uploads"].([]any) {
		tokens = append(tokens, u.(map[string]any)["token"].(string))
	}
	return out["post"].(map[string]any), tokens
}

func (e *env) postStatus(id string) int {
	e.t.Helper()
	var st int
	if err := testDB.QueryRow(`SELECT status FROM posts WHERE id = ?`, id).Scan(&st); err != nil {
		e.t.Fatal(err)
	}
	return st
}

// sizesOf is a post's media_sizes as "WxH WxH", "-" for a file still missing.
func sizesOf(post map[string]any) string {
	var out []string
	for _, it := range post["media_sizes"].([]any) {
		if m, ok := it.(map[string]any); ok {
			out = append(out, fmt.Sprintf("%vx%v", m["width"], m["height"]))
		} else {
			out = append(out, "-")
		}
	}
	return strings.Join(out, " ")
}

// mediaSizes is sizesOf for the row of a post, edit rows included.
func (e *env) mediaSizes(id string) string {
	e.t.Helper()
	var raw []byte
	if err := testDB.QueryRow(`SELECT media_sizes FROM posts WHERE id = ?`, id).Scan(&raw); err != nil {
		e.t.Fatal(err)
	}
	var sizes []any
	if err := json.Unmarshal(raw, &sizes); err != nil {
		e.t.Fatal(err)
	}
	return sizesOf(map[string]any{"media_sizes": sizes})
}

func (e *env) postPrefix(id string) string {
	pid := e.parseUint(id)
	return media.PostPrefix(pid, sign.PostDir(sign.Key(testSignMaster, "post-dir"), pid))
}

// feedIDs is a feed as the ids of the folders, which stay while a post gets another id with every edit.
func (e *env) feedIDs(query string) string {
	e.t.Helper()
	st, out := e.do(call{host: findHost, method: "GET", path: "/api/v1/feed" + query})
	if st != http.StatusOK {
		e.t.Fatalf("feed%s = %d %v", query, st, out)
	}
	var s []string
	for _, it := range out["items"].([]any) {
		s = append(s, it.(map[string]any)["folder"].(map[string]any)["id"].(string))
	}
	return strings.Join(s, ",")
}

// A folder and its post are made together and stay together.
func TestAC20_OnePostPerFolderWithValidMedia(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	post, tokens := e.kolPost(k, "  f ", "  只有文字  ", 0, 0)
	f := post["id"].(string)
	want := map[string]any{"id": f, "folder_name": "f", "list": "draft", "version": e.postOf(f), "status": 4, "reason": nil, "text": "只有文字", "media_type": 0,
		"image_urls": []any{}, "image_small_urls": []any{}, "video_url": nil, "video_poster_url": nil, "media_sizes": []any{}, "draft": nil, "sent_at": nil,
		"saved_at": rfc(e.now), "published_at": nil, "pinned": false, "was_live": false, "todo": "no_video",
		"videos": map[string]any{"uploading": 0, "processing": 0, "failed": 0, "fresh": 0, "live": 0, "refused": 0}}
	if fmt.Sprint(post) != fmt.Sprint(want) || len(tokens) != 0 {
		t.Fatalf("text post = %v, want %v; %d uploads", post, want, len(tokens))
	}
	if n := e.text(`SELECT CONCAT((SELECT COUNT(*) FROM folders WHERE kol_id = ?), (SELECT COUNT(*) FROM posts WHERE kol_id = ? AND folder_id = ?))`, k.id, k.id, f); n != "11" {
		t.Fatalf("folders and posts: %s", n)
	}

	for _, c := range []struct {
		body  map[string]any
		field string
	}{
		{map[string]any{"text": "  ", "media_type": 0, "media_count": 0}, "text"},
		{map[string]any{"text": strings.Repeat("字", 2001), "media_type": 1, "media_count": 1}, "text"},
		{map[string]any{"text": "x", "media_type": 0, "media_count": 1}, "media_count"},
		{map[string]any{"text": "x", "media_type": 1, "media_count": 0}, "media_count"},
		{map[string]any{"text": "x", "media_type": 1, "media_count": 10}, "media_count"},
		{map[string]any{"text": "x", "media_type": 2, "media_count": 2}, "media_count"},
		{map[string]any{"text": "x", "media_type": 1}, "media_count"},
		{map[string]any{"text": "x", "media_type": 3, "media_count": 1}, "media_type"},
		{map[string]any{"text": "x", "media_count": 0}, "media_type"},
		{map[string]any{"folder_name": " ", "text": "x", "media_type": 0, "media_count": 0}, "folder_name"},
		{map[string]any{"folder_name": strings.Repeat("字", 65), "text": "x", "media_type": 0, "media_count": 0}, "folder_name"},
	} {
		if c.body["folder_name"] == nil {
			c.body["folder_name"] = "g"
		}
		out := e.kolDo(k, "POST", "/posts", c.body, http.StatusBadRequest)
		expectErr(t, http.StatusBadRequest, out, http.StatusBadRequest, "INVALID_ARGUMENT")
		if out["error"].(map[string]any)["field"] != c.field {
			t.Fatalf("%v: field %v, want %s", c.body, out, c.field)
		}
	}
	if n := e.text(`SELECT COUNT(*) FROM folders WHERE kol_id = ?`, k.id); n != "1" {
		t.Fatalf("%s folders after refused posts", n)
	}
	// Media posts may have no text. What has not arrived has no address yet.
	post, tokens = e.kolPost(k, "g", "", 1, 9)
	if post["status"] != 1.0 || post["text"] != "" || post["todo"] != "media" || len(tokens) != 9 {
		t.Fatalf("image post = %v, %d uploads", post, len(tokens))
	}
	id := e.postOf(post["id"].(string))
	e.exec(`UPDATE posts SET media_sizes = JSON_SET(media_sizes, '$[8]', JSON_OBJECT('width', 1, 'height', 1)) WHERE id = ?`, id)
	post = e.post(k, post["id"].(string))
	for field, name := range map[string]string{"image_urls": "img/8-large.bin", "image_small_urls": "img/8-small.bin"} {
		urls := post[field].([]any)
		if len(urls) != 9 || urls[7] != nil || !strings.HasPrefix(urls[8].(string), "https://"+staticHost+"/"+e.postPrefix(id)+name+"#") {
			t.Fatalf("%s = %v", field, urls)
		}
	}
}

func TestAC21_UploadTokensCarryPerFileLimits(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	key := sign.Key(testSignMaster, "upload")
	post, tokens := we.kolPost(k, "img", "", 1, 3)
	if len(tokens) != 3 {
		t.Fatalf("%d image tokens", len(tokens))
	}
	id := we.postOf(post["id"].(string)) // the files belong to a version, not to the folder
	for i, tok := range tokens {
		c, err := sign.ParseUploadToken(key, tok, we.now)
		if err != nil || c.Kind != sign.KindPost || c.TargetID != id || c.Slot != i || c.MaxBytes != 20<<20 {
			t.Fatalf("image token %d = %+v %v", i, c, err)
		}
	}
	vpost, vtokens := we.kolPost(k, "vid", "", 2, 1)
	c, err := sign.ParseUploadToken(key, vtokens[0], we.now)
	if len(vtokens) != 1 || err != nil || c.TargetID != we.postOf(vpost["id"].(string)) || c.Slot != 0 || c.MaxBytes != 50<<20 {
		t.Fatalf("video token = %+v %v", c, err)
	}
	// The transcoder holds the limit and the slot range.
	expectTusErr(t, we.create(tokens[0], 20<<20+1), http.StatusRequestEntityTooLarge, "MEDIA_INVALID")
	expectTusErr(t, we.create(vtokens[0], 50<<20+1), http.StatusRequestEntityTooLarge, "MEDIA_INVALID")
	beyond := sign.UploadToken(key, sign.UploadClaims{Kind: sign.KindPost, TargetID: id, Slot: 3, MaxBytes: 100, Exp: we.now.Unix() + 60})
	expectTusErr(t, we.create(beyond, 10), http.StatusNotFound, "NOT_FOUND")
	text := we.postOf(we.kolFolder(k, "text"))
	forged := sign.UploadToken(key, sign.UploadClaims{Kind: sign.KindPost, TargetID: text, MaxBytes: 100, Exp: we.now.Unix() + 60})
	expectTusErr(t, we.create(forged, 10), http.StatusNotFound, "NOT_FOUND")
}

// AC22/23: an image post stays invisible and unsavable until its last image is processed, its KOL has sent it in and a
// reviewer has passed it. Then it is published once, with webp files where its URLs point.
func TestAC22_ImagePostWaitsForItsKolAndAReviewer(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	k := we.newKol()
	post, tokens := we.kolPost(k, "f", "两张图", 1, 2)
	f := post["id"].(string)
	id := we.postOf(f)
	we.addVideo(f, "v", 5)
	u := we.createUser()
	if w := we.upload(tokens[1], png); w.Code != http.StatusNoContent {
		t.Fatalf("image 1 = %d %s", w.Code, w.Body)
	}
	if st := we.postStatus(id); st != 1 {
		t.Fatalf("after one of two images: status %d", st)
	}
	if got := we.feedIDs("?kol_id=" + k.id); got != "" {
		t.Fatalf("feed shows an unfinished post: %s", got)
	}
	st, out := we.save(u.token, f)
	expectErr(t, st, out, http.StatusConflict, "NOT_SAVABLE")
	// The same slot again replaces its file and still counts once.
	if w := we.upload(tokens[1], png); w.Code != http.StatusNoContent || we.postStatus(id) != 1 {
		t.Fatalf("image 1 again = %d, status %d", w.Code, we.postStatus(id))
	}
	if w := we.upload(tokens[0], png); w.Code != http.StatusNoContent {
		t.Fatalf("image 0 = %d %s", w.Code, w.Body)
	}
	if st := we.postStatus(id); st != 4 {
		t.Fatalf("after both images: status %d", st)
	}
	we.now = we.now.Add(time.Minute)
	sent := we.now
	for _, when := range []string{"sent in", "reviewed"} {
		if got := we.feedIDs("?kol_id=" + k.id); got != "" {
			t.Fatalf("feed shows a post that is not %s: %s", when, got)
		}
		st, out = we.save(u.token, f)
		expectErr(t, st, out, http.StatusConflict, "NOT_SAVABLE")
		we.send(k, f)
	}
	we.now = we.now.Add(time.Minute)
	we.judge(f, 3)
	st, out = we.do(call{host: findHost, method: "GET", path: "/api/v1/feed?kol_id=" + k.id})
	items := out["items"].([]any)
	if st != http.StatusOK || len(items) != 1 {
		t.Fatalf("feed = %d %v", st, out)
	}
	p := items[0].(map[string]any)
	if p["id"] != id || p["text"] != "两张图" || p["media_type"] != 1.0 || p["published_at"] != rfc(sent) || p["status"] != nil {
		t.Fatalf("feed post = %v", p)
	}
	for _, url := range append(p["image_urls"].([]any), p["image_small_urls"].([]any)...) {
		if !bytes.HasPrefix(we.picture(url), []byte("RIFF")) {
			t.Fatalf("%s is not a stored webp", url)
		}
	}
	st, out = we.save(u.token, f)
	expectSaved(t, st, out)
	// Once it is complete, no more uploads.
	expectTusErr(t, we.create(tokens[0], len(png)), http.StatusConflict, "INVALID_STATE")
}

func TestAC23_VideoPostWaitsForReview(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, _ := samples(t)
	k := we.newKol()
	post, tokens := we.kolPost(k, "f", "看视频", 2, 1)
	f := post["id"].(string)
	id := we.postOf(f)
	if w := we.upload(tokens[0], mp4); w.Code != http.StatusNoContent {
		t.Fatalf("upload = %d %s", w.Code, w.Body)
	}
	if st := we.postStatus(id); st != 2 {
		t.Fatalf("after upload: status %d, want 2", st)
	}
	if got := we.feedIDs("?kol_id=" + k.id); got != "" {
		t.Fatalf("feed shows a processing post: %s", got)
	}
	we.w.ProcessPost(context.Background(), we.parseUint(id))
	if st := we.postStatus(id); st != 4 {
		t.Fatalf("after transcode: status %d, want 4", st)
	}
	we.pass(k, f)
	_, out := we.do(call{host: findHost, method: "GET", path: "/api/v1/feed?kol_id=" + k.id})
	p := out["items"].([]any)[0].(map[string]any)
	obj := objectOf(p["video_url"])
	data := we.static.Get(obj)
	moov, mdat := bytes.Index(data, []byte("moov")), bytes.Index(data, []byte("mdat"))
	if obj != we.postPrefix(id)+"video.mp4" || moov < 0 || mdat < 0 || moov > mdat {
		t.Fatalf("%s: %d bytes, moov at %d, mdat at %d: not a faststart mp4", obj, len(data), moov, mdat)
	}
	for _, d := range []string{"originals", "work", "starts"} {
		if left, _ := os.ReadDir(filepath.Join(we.w.Dir, d)); len(left) != 0 {
			t.Fatalf("%s left: %v", d, left)
		}
	}
}

// statusLog makes every write of a status to a post observable, including a redundant one: a test-only trigger records
// each.
func (e *env) statusLog() {
	e.t.Helper()
	for _, q := range []string{
		`CREATE TABLE IF NOT EXISTS test_status_log (post_id BIGINT UNSIGNED NOT NULL, status TINYINT NOT NULL)`,
		`DROP TRIGGER IF EXISTS test_status_log`,
		`CREATE TRIGGER test_status_log AFTER UPDATE ON posts FOR EACH ROW INSERT INTO test_status_log VALUES (NEW.id, NEW.status)`,
	} {
		if _, err := testDB.Exec(q); err != nil {
			e.t.Fatal(err)
		}
	}
}

// entered is how often a post was written with a status since statusLog.
func (e *env) entered(id string, status int) int {
	e.t.Helper()
	return int(e.parseUint(e.text(`SELECT COUNT(*) FROM test_status_log WHERE post_id = ? AND status = ?`, id, status)))
}

// TestRule_PostComplete: images finishing at the same time complete the post exactly once.
func TestRule_PostComplete(t *testing.T) {
	we := newWorkerEnv(t)
	we.statusLog()
	_, png := samples(t)
	k := we.newKol()
	post, tokens := we.kolPost(k, "f", "", 1, 6)
	id := we.postOf(post["id"].(string))
	// Hold every image after it is stored until all six are, so all six then write their sizes at once:
	// only the row lock stands between them and lost sizes or several publishes.
	var stored sync.WaitGroup
	stored.Add(len(tokens))
	we.static.OnPut = func(key string) {
		if strings.HasSuffix(key, "-small.bin") { // each image's last file
			stored.Done()
			stored.Wait()
		}
	}
	var wg sync.WaitGroup
	codes := make([]int, len(tokens))
	for i, tok := range tokens {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = we.upload(tok, png).Code
		}()
	}
	wg.Wait()
	for i, c := range codes {
		if c != http.StatusNoContent {
			t.Fatalf("image %d = %d", i, c)
		}
	}
	if st := we.postStatus(id); st != 4 {
		t.Fatalf("status %d, want 4", st)
	}
	if n := len(we.static.Keys(we.postPrefix(id) + "img/")); n != 12 {
		t.Fatalf("%d files of 6 images stored", n)
	}
	if n := we.entered(id, 4); n != 1 {
		t.Fatalf("post entered 4 %d times, want once", n)
	}
}

// A re-upload of a slot that finishes after the post was published and hidden keeps the slot's file:
// deleting it would leave the post without that image once it is shown again.
func TestRule_LateImageOfHiddenPostKept(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	k := we.newKol()
	post, tokens := we.kolPost(k, "f", "", 1, 2)
	f := post["id"].(string)
	id := we.postOf(f)
	if w := we.upload(tokens[0], png); w.Code != http.StatusNoContent {
		t.Fatalf("image 0 = %d", w.Code)
	}
	var once sync.Once
	we.static.OnPut = func(key string) {
		once.Do(func() { // image 0 again is stored; meanwhile image 1 completes the post, it passes and the KOL hides it
			we.static.OnPut = nil
			if w := we.upload(tokens[1], png); w.Code != http.StatusNoContent {
				t.Errorf("image 1 = %d", w.Code)
			}
			if got := we.mediaSizes(id); got != "64x48 64x48" {
				t.Errorf("sent in with sizes %s", got)
			}
			we.pass(k, f)
			we.hide(k, f, true)
		})
	}
	if w := we.upload(tokens[0], makeImage(t, "late.png", 30, 20)); w.Code != http.StatusNoContent {
		t.Fatalf("late re-upload = %d %s", w.Code, w.Body)
	}
	if got := we.mediaSizes(id); got != "30x20 64x48" {
		t.Fatalf("sizes after the re-upload = %s", got)
	}
	if n := len(we.static.Keys(we.postPrefix(id) + "img/")); n != 4 || we.postStatus(id) != 6 {
		t.Fatalf("%d files, status %d; want 4 and 6", n, we.postStatus(id))
	}
}

// A video post whose transcode fails ends failed (2 -> 3) with nothing stored or left on disk.
func TestRule_VideoPostTranscodeFails(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, _ := samples(t)
	k := we.newKol()
	post, tokens := we.kolPost(k, "f", "", 2, 1)
	id := we.postOf(post["id"].(string))
	if w := we.upload(tokens[0], mp4); w.Code != http.StatusNoContent {
		t.Fatalf("upload = %d", w.Code)
	}
	os.Remove(filepath.Join(we.w.Dir, "originals", "p"+id)) // e.g. lost with the disk
	we.static.Seed(we.postPrefix(id)+"video.mp4", []byte("partial"), we.now)
	we.w.ProcessPost(context.Background(), we.parseUint(id))
	if st := we.postStatus(id); st != 3 {
		t.Fatalf("status %d, want 3", st)
	}
	if keys := we.static.Keys(we.postPrefix(id)); len(keys) != 0 {
		t.Fatalf("objects of a failed post kept: %v", keys)
	}
	if left, _ := os.ReadDir(filepath.Join(we.w.Dir, "starts")); len(left) != 0 {
		t.Fatalf("start counters left: %v", left)
	}
}

func TestRule_PostMediaRejected(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, png := samples(t)
	k := we.newKol()
	// One bad image fails the whole post. The good ones stay, for the KOL to choose only the bad one again.
	post, tokens := we.kolPost(k, "img", "", 1, 2)
	f := post["id"].(string)
	id := we.postOf(f)
	if w := we.upload(tokens[0], png); w.Code != http.StatusNoContent {
		t.Fatalf("good image = %d", w.Code)
	}
	expectTusErr(t, we.upload(tokens[1], mp4), http.StatusUnsupportedMediaType, "MEDIA_INVALID")
	if st := we.postStatus(id); st != 3 {
		t.Fatalf("status %d, want 3", st)
	}
	if p := we.post(k, f); p["list"] != "draft" || p["todo"] != "media" || sizesOf(p) != "64x48 -" || p["image_urls"].([]any)[1] != nil || we.picture(p["image_urls"].([]any)[0]) == nil {
		t.Fatalf("the KOL sees %v", p)
	}
	expectTusErr(t, we.create(tokens[0], len(png)), http.StatusConflict, "INVALID_STATE")
	// A video post that is not a video fails too.
	vpost, vtokens := we.kolPost(k, "vid", "", 2, 1)
	expectTusErr(t, we.upload(vtokens[0], png), http.StatusUnsupportedMediaType, "MEDIA_INVALID")
	if p := we.post(k, vpost["id"].(string)); p["status"] != 3.0 || p["video_url"] != nil {
		t.Fatalf("video post %v, want status 3", p)
	}
}

// Concurrency rule 1 for posts: a post deleted, with its folder and videos, while its media is being stored ends with
// nothing stored, and what was judged stays on record.
func TestRule_DeleteCascade(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, png := samples(t)
	k := we.newKol()
	del := func(f string) func(string) {
		return func(string) {
			we.static.OnPut = nil
			we.kolDo(k, "DELETE", "/posts/"+f, nil, http.StatusNoContent)
		}
	}
	gone := func(when, f string) {
		t.Helper()
		if n := we.text(`SELECT CONCAT((SELECT COUNT(*) FROM folders WHERE kol_id = ?), (SELECT COUNT(*) FROM posts WHERE kol_id = ?), (SELECT COUNT(*) FROM videos WHERE folder_id = ?))`, k.id, k.id, f); n != "000" {
			t.Fatalf("%s: folders, posts, videos left: %s", when, n)
		}
		we.waitNoFiles("posts/")
		we.waitNoFiles("covers/")
		we.waitNoObjects("videos/")
		we.expectLocalEmpty("originals", "work", "starts")
	}

	post, tokens := we.kolPost(k, "vid", "", 2, 1)
	f := post["id"].(string)
	if w := we.upload(tokens[0], mp4); w.Code != http.StatusNoContent {
		t.Fatalf("upload = %d", w.Code)
	}
	id := we.postOf(f)
	we.static.OnPut = del(f)
	we.w.ProcessPost(context.Background(), we.parseUint(id))
	gone("the post's own video in the works", f)

	post, tokens = we.kolPost(k, "img", "", 1, 2)
	f = post["id"].(string)
	we.static.OnPut = del(f)
	expectTusErr(t, we.upload(tokens[0], png), http.StatusNotFound, "NOT_FOUND")
	gone("an image on its way", f)

	// A refused post with a draft, one video done and one in the works.
	f = we.draft(k, 1, 2)
	done := we.addVideo(f, "v", 5)
	we.videos.Seed(media.SegmentObject(we.parseUint(done), 0), []byte("ts"), we.now)
	we.static.Seed(media.CoverPrefix(we.parseUint(done))+"x.bin", []byte("x"), we.now)
	we.send(k, f)
	we.judge(f, 0)
	we.edit(k, f, "better", 1, 2, 0)
	v, up := we.kolVideo(k, f, int64(len(mp4)))
	if w := we.upload(up["token"].(string), mp4); w.Code != http.StatusNoContent {
		t.Fatalf("upload = %d %s", w.Code, w.Body)
	}
	var once sync.Once // the segments go up side by side
	we.videos.OnPut = func(string) { once.Do(func() { del(f)("") }) }
	we.w.Process(context.Background(), we.parseUint(v))
	gone("a draft and a video in the works", f)
	if we.verdictRows(f) != "1" {
		t.Fatal("the verdict is gone too")
	}

	// At the same time as a save or a submission: whichever is second comes too late.
	for name, c := range map[string]call{
		"save":    {method: "PUT", path: "", body: map[string]any{"text": "x", "media_type": 1, "keep": []int{0, 1}}},
		"send in": {method: "PUT", path: "/sent", body: map[string]any{"sent": true}},
	} {
		for range 5 {
			f := we.draft(k, 1, 2)
			we.addVideo(f, "v", 5)
			c := c
			c.path, c.token = "/api/v1/kol/posts/"+f+c.path, k.token
			c.body.(map[string]any)["from"] = we.post(k, f)["version"]
			var deleted, st int
			var wg sync.WaitGroup
			wg.Go(func() { deleted = we.raw(call{method: "DELETE", path: "/api/v1/kol/posts/" + f, token: k.token}).Code })
			wg.Go(func() { st = we.raw(c).Code })
			wg.Wait()
			switch {
			case deleted == http.StatusNoContent && (st == http.StatusNotFound || name == "save" && (st == http.StatusOK || st == http.StatusInternalServerError)):
				gone(name, f) // 500: the files went while they were being copied
			case deleted == http.StatusConflict && name == "send in" && st == http.StatusOK:
				we.cancel(k, f)
				del(f)("")
				gone(name, f)
			default:
				t.Fatalf("%s = %d, delete = %d", name, st, deleted)
			}
		}
	}
}

// AC118: what users have never seen can be deleted, with all that is in it. What they have can only be hidden.
func TestAC118_DeleteOnlyNeverOnline(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser()
	del := func(f string, want int) {
		t.Helper()
		e.kolDo(k, "DELETE", "/posts/"+f, nil, want)
		if want == http.StatusNoContent {
			e.kolDo(k, "GET", "/posts/"+f, nil, http.StatusNotFound)
			e.kolDo(k, "DELETE", "/posts/"+f, nil, http.StatusNotFound)
			if n := e.text(`SELECT COUNT(*) FROM folders WHERE id = ?`, f); n != "0" {
				t.Fatal("the folder is still there")
			}
		} else if p := e.post(k, f); p["was_live"] != (p["list"] != "waiting") {
			t.Fatalf("not deleted: %v", p)
		}
	}
	draft := e.kolFolder(k, "draft")
	v := e.addVideo(draft, "v", 5)
	e.send(k, draft)
	del(draft, http.StatusConflict) // it waits
	e.cancel(k, draft)
	del(draft, http.StatusNoContent)
	if n := e.text(`SELECT COUNT(*) FROM videos WHERE id = ?`, v); n != "0" {
		t.Fatal("the video is still there")
	}
	refused := e.kolFolder(k, "refused")
	e.addVideo(refused, "v", 5)
	e.send(k, refused)
	e.judge(refused, 0)
	del(refused, http.StatusNoContent)

	f := e.published(k)
	v = e.addVideo(f, "v", 3)
	e.save(u.token, f)
	del(f, http.StatusConflict)
	e.hide(k, f, true)
	del(f, http.StatusConflict)
	e.change(f, 0)
	del(f, http.StatusConflict)
	e.edit(k, f, "better", 0, 0) // whatever becomes of the row
	e.pass(k, f)
	e.change(f, 0)
	del(f, http.StatusConflict)
	e.change(f, 3)
	// Its videos he can delete one by one; those who saved it keep an empty folder.
	e.kolDo(k, "DELETE", "/videos/"+v, nil, http.StatusNoContent)
	del(f, http.StatusConflict)
	if s := e.list(u.token, "/api/v1/saves"); ids(s, "folder_id") != f || s[0]["video_count"] != 0.0 {
		t.Fatalf("a saver has %v", s)
	}
	// One that was let through only later was online too.
	later := e.kolFolder(k, "later")
	e.addVideo(later, "v", 5)
	e.send(k, later)
	e.judge(later, 0)
	e.change(later, 3)
	e.change(later, 0)
	del(later, http.StatusConflict)
}

func TestRule_PostHide(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	hidden := func(f string, body any, code string) {
		t.Helper()
		st, out := e.do(call{method: "PUT", path: "/api/v1/kol/posts/" + f + "/hidden", token: k.token, body: body})
		expectErr(t, st, out, map[string]int{"INVALID_STATE": 409, "INVALID_ARGUMENT": 400}[code], code)
	}
	yes := map[string]bool{"hidden": true}
	f := e.kolFolder(k, "f")
	e.addVideo(f, "v", 5)
	hidden(f, yes, "INVALID_STATE") // a draft
	e.send(k, f)
	hidden(f, yes, "INVALID_STATE") // it waits for its review
	e.judge(f, 0)
	hidden(f, yes, "INVALID_STATE")
	e.pass(k, f)
	post := e.post(k, f)
	u, late := e.createUser(), e.createUser()
	e.save(u.token, f)

	e.now = e.now.Add(time.Hour)
	if p := e.hide(k, f, true); p["status"] != 6.0 || p["list"] != "hidden" || p["published_at"] != post["published_at"] {
		t.Fatalf("hidden = %v", p)
	}
	e.hide(k, f, true) // idempotent
	if got := e.feedIDs("?kol_id=" + k.id); got != "" {
		t.Fatalf("feed shows a hidden post: %s", got)
	}
	st, out := e.save(late.token, f)
	expectErr(t, st, out, http.StatusConflict, "NOT_SAVABLE")
	st, out = e.save(u.token, f)
	expectSaved(t, st, out)
	if got := ids(e.list(u.token, "/api/v1/saves"), "folder_id"); got != f {
		t.Fatalf("saver lost the folder: %s", got)
	}
	if p := e.hide(k, f, false); p["status"] != 5.0 || p["list"] != "published" || p["published_at"] != post["published_at"] || e.feedIDs("?kol_id="+k.id) != f {
		t.Fatalf("shown again = %v, feed %s", p, e.feedIDs("?kol_id="+k.id))
	}
	hidden(f, map[string]any{}, "INVALID_ARGUMENT") // the body must say which
}

func (e *env) waitNoFiles(prefix string) {
	e.t.Helper()
	for range 200 {
		if len(e.static.Keys(prefix)) == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	e.t.Fatalf("objects under %s were not deleted: %v", prefix, e.static.Keys(prefix))
}

func TestRule_DailyCleanupPosts(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	start := we.now
	old := start.Add(-48 * time.Hour)
	stale, _ := we.kolPost(k, "stale", "", 1, 2) // never finished uploading
	queued, _ := we.kolPost(k, "queued", "", 2, 1)
	staleID, liveID, queuedID := we.postOf(stale["id"].(string)), we.postOf(we.kolFolder(k, "live")), we.postOf(queued["id"].(string))
	we.exec(`UPDATE posts SET status = 2 WHERE id = ?`, queuedID)
	we.static.Seed(we.postPrefix(staleID)+"img/0-large.bin", []byte("x"), old)
	we.static.Seed(we.postPrefix(liveID)+"img/0-large.bin", []byte("x"), old)
	we.static.Seed(we.postPrefix(queuedID)+"video.mp4", []byte("x"), old)
	we.static.Seed("posts/999000001-0123456789abcdef/img/0-large.bin", []byte("no row"), old)
	// Outside its live post's directory: a wrong POST_DIR_SIGN_KEY, so alerted and kept, never deleted.
	wrongDir := "posts/" + liveID + "-0000000000000000/img/0-large.bin"
	we.static.Seed(wrongDir, []byte("wrong dir"), old)
	we.static.Seed("posts/junk", []byte("x"), old)
	// Local leftovers of a video post that is no longer queued are removed; a queued one's are kept.
	os.WriteFile(filepath.Join(we.w.Dir, "originals", "p999000002"), []byte("x"), 0o600)
	os.WriteFile(filepath.Join(we.w.Dir, "originals", "p"+queuedID), []byte("x"), 0o600)

	we.now = start.Add(25 * time.Hour)
	we.w.Cleanup(context.Background())
	if st := we.postStatus(staleID); st != 3 {
		t.Fatalf("stale post status %d, want 3", st)
	}
	if _, err := os.Stat(filepath.Join(we.w.Dir, "originals", "p999000002")); !os.IsNotExist(err) {
		t.Fatal("original of a gone post kept")
	}
	if _, err := os.Stat(filepath.Join(we.w.Dir, "originals", "p"+queuedID)); err != nil {
		t.Fatal("original of a queued post removed")
	}
	want := []string{we.postPrefix(staleID) + "img/0-large.bin", we.postPrefix(liveID) + "img/0-large.bin", we.postPrefix(queuedID) + "video.mp4", wrongDir}
	if got := we.static.Keys("posts/"); strings.Join(got, " ") != strings.Join(sortedCopy(want), " ") {
		t.Fatalf("post media after sweep: %v, want %v", got, sortedCopy(want))
	}
}

func sortedCopy(s []string) []string {
	out := append([]string{}, s...)
	slices.Sort(out)
	return out
}

// The queue takes video posts as well as folder videos.
func TestRule_QueueRunsVideoPosts(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, _ := samples(t)
	k := we.newKol()
	post, tokens := we.kolPost(k, "f", "", 2, 1)
	id := we.postOf(post["id"].(string))
	if w := we.upload(tokens[0], mp4); w.Code != http.StatusNoContent {
		t.Fatalf("upload = %d", w.Code)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { we.w.RunQueue(ctx); close(done) }()
	deadline := time.Now().Add(60 * time.Second)
	for we.postStatus(id) == 2 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	<-done
	if st := we.postStatus(id); st != 4 {
		t.Fatalf("status %d, want 4", st)
	}
}
