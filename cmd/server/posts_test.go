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

// kolPost creates a post through the API and returns the post and its upload tokens.
func (e *env) kolPost(k kolAccount, folderID, text string, mediaType, count int) (map[string]any, []string) {
	e.t.Helper()
	out := e.kolDo(k, "POST", "/posts", map[string]any{"folder_id": folderID, "text": text, "media_type": mediaType, "media_count": count}, http.StatusCreated)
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

func (e *env) feedIDs(query string) string {
	e.t.Helper()
	st, out := e.do(call{host: findHost, method: "GET", path: "/api/v1/feed" + query})
	if st != http.StatusOK {
		e.t.Fatalf("feed%s = %d %v", query, st, out)
	}
	var s []string
	for _, it := range out["items"].([]any) {
		s = append(s, it.(map[string]any)["id"].(string))
	}
	return strings.Join(s, ",")
}

func TestAC20_OnePostPerFolderWithValidMedia(t *testing.T) {
	e := newEnv(t)
	k, other := e.newKol(), e.newKol()
	f := e.kolFolder(k, "f")
	post, tokens := e.kolPost(k, f, "  只有文字  ", 0, 0)
	if post["status"] != 4.0 || post["text"] != "只有文字" || post["published_at"] != nil || post["reason"] != nil ||
		len(tokens) != 0 || post["video_url"] != nil || len(post["image_urls"].([]any)) != 0 {
		t.Fatalf("text post = %v %v", post, tokens)
	}
	if fo := post["folder"].(map[string]any); fo["id"] != f || fo["name"] != "f" {
		t.Fatalf("folder = %v", fo)
	}
	if kb := post["kol"].(map[string]any); kb["id"] != k.id || kb["avatar_url"] != nil {
		t.Fatalf("kol = %v", kb)
	}
	st, out := e.do(call{method: "POST", path: "/api/v1/kol/posts", token: k.token,
		body: map[string]any{"folder_id": f, "text": "again", "media_type": 0, "media_count": 0}})
	expectErr(t, st, out, http.StatusConflict, "FOLDER_HAS_POST")
	// A folder with a post cannot be deleted (D1).
	st, out = e.do(call{method: "DELETE", path: "/api/v1/kol/folders/" + f, token: k.token})
	expectErr(t, st, out, http.StatusConflict, "FOLDER_HAS_POST")

	g := e.kolFolder(k, "g")
	for _, c := range []struct {
		body  map[string]any
		field string
	}{
		{map[string]any{"folder_id": g, "text": "  ", "media_type": 0, "media_count": 0}, "text"},
		{map[string]any{"folder_id": g, "text": strings.Repeat("字", 2001), "media_type": 1, "media_count": 1}, "text"},
		{map[string]any{"folder_id": g, "text": "x", "media_type": 0, "media_count": 1}, "media_count"},
		{map[string]any{"folder_id": g, "text": "x", "media_type": 1, "media_count": 0}, "media_count"},
		{map[string]any{"folder_id": g, "text": "x", "media_type": 1, "media_count": 10}, "media_count"},
		{map[string]any{"folder_id": g, "text": "x", "media_type": 2, "media_count": 2}, "media_count"},
		{map[string]any{"folder_id": g, "text": "x", "media_type": 1}, "media_count"},
		{map[string]any{"folder_id": g, "text": "x", "media_type": 3, "media_count": 1}, "media_type"},
		{map[string]any{"folder_id": g, "text": "x", "media_count": 0}, "media_type"},
		{map[string]any{"folder_id": "abc", "text": "x", "media_type": 0, "media_count": 0}, "folder_id"},
	} {
		st, out := e.do(call{method: "POST", path: "/api/v1/kol/posts", token: k.token, body: c.body})
		expectErr(t, st, out, http.StatusBadRequest, "INVALID_ARGUMENT")
		if out["error"].(map[string]any)["field"] != c.field {
			t.Fatalf("%v: field %v, want %s", c.body, out, c.field)
		}
	}
	// Someone else's folder, or none, is NOT_FOUND; media posts may have empty text (D2's mirror).
	for _, fid := range []string{g, "999999999"} {
		st, out := e.do(call{method: "POST", path: "/api/v1/kol/posts", token: other.token,
			body: map[string]any{"folder_id": fid, "text": "x", "media_type": 0, "media_count": 0}})
		expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	}
	post, _ = e.kolPost(k, g, "", 1, 9)
	if post["status"] != 1.0 || post["published_at"] != nil || post["text"] != "" {
		t.Fatalf("image post = %v", post)
	}
	for field, name := range map[string]string{"image_urls": "img/8-large.bin", "image_small_urls": "img/8-small.bin"} {
		urls := post[field].([]any)
		if len(urls) != 9 || !strings.HasPrefix(urls[8].(string), "https://"+staticHost+"/"+e.postPrefix(post["id"].(string))+name+"#") {
			t.Fatalf("%s = %v", field, urls)
		}
	}
}

func TestAC21_UploadTokensCarryPerFileLimits(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	key := sign.Key(testSignMaster, "upload")
	post, tokens := we.kolPost(k, we.kolFolder(k, "img"), "", 1, 3)
	if len(tokens) != 3 {
		t.Fatalf("%d image tokens", len(tokens))
	}
	for i, tok := range tokens {
		c, err := sign.ParseUploadToken(key, tok, we.now)
		if err != nil || c.Kind != sign.KindPost || c.TargetID != post["id"] || c.Slot != i || c.MaxBytes != 20<<20 {
			t.Fatalf("image token %d = %+v %v", i, c, err)
		}
	}
	vpost, vtokens := we.kolPost(k, we.kolFolder(k, "vid"), "", 2, 1)
	c, err := sign.ParseUploadToken(key, vtokens[0], we.now)
	if len(vtokens) != 1 || err != nil || c.TargetID != vpost["id"] || c.Slot != 0 || c.MaxBytes != 50<<20 {
		t.Fatalf("video token = %+v %v", c, err)
	}
	// The transcoder holds the limit and the slot range.
	expectTusErr(t, we.create(tokens[0], 20<<20+1), http.StatusRequestEntityTooLarge, "MEDIA_INVALID")
	expectTusErr(t, we.create(vtokens[0], 50<<20+1), http.StatusRequestEntityTooLarge, "MEDIA_INVALID")
	beyond := sign.UploadToken(key, sign.UploadClaims{Kind: sign.KindPost, TargetID: post["id"].(string), Slot: 3, MaxBytes: 100, Exp: we.now.Unix() + 60})
	expectTusErr(t, we.create(beyond, 10), http.StatusNotFound, "NOT_FOUND")
	text, _ := we.kolPost(k, we.kolFolder(k, "text"), "t", 0, 0)
	forged := sign.UploadToken(key, sign.UploadClaims{Kind: sign.KindPost, TargetID: text["id"].(string), MaxBytes: 100, Exp: we.now.Unix() + 60})
	expectTusErr(t, we.create(forged, 10), http.StatusNotFound, "NOT_FOUND")
}

// AC22/23: an image post stays invisible and unsavable until its last image is processed and a reviewer has passed it, then
// it is published once, with webp files where its URLs point.
func TestAC22_ImagePostWaitsWhenAllImagesAreIn(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	k := we.newKol()
	f := we.kolFolder(k, "f")
	post, tokens := we.kolPost(k, f, "两张图", 1, 2)
	id := post["id"].(string)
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
	sent := we.now
	we.now = we.now.Add(time.Minute)
	if w := we.upload(tokens[0], png); w.Code != http.StatusNoContent {
		t.Fatalf("image 0 = %d %s", w.Code, w.Body)
	}
	if st := we.postStatus(id); st != 4 {
		t.Fatalf("after both images: status %d", st)
	}
	if got := we.feedIDs("?kol_id=" + k.id); got != "" {
		t.Fatalf("feed shows a post nobody has reviewed: %s", got)
	}
	st, out = we.save(u.token, f)
	expectErr(t, st, out, http.StatusConflict, "NOT_SAVABLE")
	we.pass(f)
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

func TestAC23_VideoPostWaitsAfterTranscode(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, _ := samples(t)
	k := we.newKol()
	post, tokens := we.kolPost(k, we.kolFolder(k, "f"), "看视频", 2, 1)
	id := post["id"].(string)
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
	we.pass(we.folderOfPost(id))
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

// TestRule_PostComplete: images finishing at the same time send the post in for review exactly once.
func TestRule_PostComplete(t *testing.T) {
	we := newWorkerEnv(t)
	we.statusLog()
	_, png := samples(t)
	k := we.newKol()
	post, tokens := we.kolPost(k, we.kolFolder(k, "f"), "", 1, 6)
	id := post["id"].(string)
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
	f := we.kolFolder(k, "f")
	post, tokens := we.kolPost(k, f, "", 1, 2)
	id := post["id"].(string)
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
			we.pass(f)
			we.kolDo(k, "PUT", "/posts/"+id+"/hidden", map[string]bool{"hidden": true}, http.StatusOK)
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
	post, tokens := we.kolPost(k, we.kolFolder(k, "f"), "", 2, 1)
	id := post["id"].(string)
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

// Concurrency rule 2: two posts racing for one folder end with exactly one.
func TestRule_ConcurrentPostsOnOneFolder(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	f := e.kolFolder(k, "f")
	var wg sync.WaitGroup
	codes := make([]int, 8)
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i], _ = e.do(call{method: "POST", path: "/api/v1/kol/posts", token: k.token,
				body: map[string]any{"folder_id": f, "text": "t", "media_type": 0, "media_count": 0}})
		}()
	}
	wg.Wait()
	created := 0
	for _, c := range codes {
		switch c {
		case http.StatusCreated:
			created++
		case http.StatusConflict:
		default:
			t.Fatalf("codes %v", codes)
		}
	}
	if created != 1 {
		t.Fatalf("codes %v, want exactly one 201", codes)
	}
}

func TestRule_PostMediaRejected(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, png := samples(t)
	k := we.newKol()
	// One bad image fails the whole post and removes the images already stored.
	post, tokens := we.kolPost(k, we.kolFolder(k, "img"), "", 1, 2)
	id := post["id"].(string)
	if w := we.upload(tokens[0], png); w.Code != http.StatusNoContent {
		t.Fatalf("good image = %d", w.Code)
	}
	expectTusErr(t, we.upload(tokens[1], mp4), http.StatusUnsupportedMediaType, "MEDIA_INVALID")
	if st := we.postStatus(id); st != 3 {
		t.Fatalf("status %d, want 3", st)
	}
	if keys := we.static.Keys(we.postPrefix(id)); len(keys) != 0 {
		t.Fatalf("images of a failed post kept: %v", keys)
	}
	expectTusErr(t, we.create(tokens[0], len(png)), http.StatusConflict, "INVALID_STATE")
	// A video post that is not a video fails too.
	vpost, vtokens := we.kolPost(k, we.kolFolder(k, "vid"), "", 2, 1)
	expectTusErr(t, we.upload(vtokens[0], png), http.StatusUnsupportedMediaType, "MEDIA_INVALID")
	if st := we.postStatus(vpost["id"].(string)); st != 3 {
		t.Fatalf("video post status %d, want 3", st)
	}
	// A failed post can be deleted (D8), which frees its folder.
	we.kolDo(k, "DELETE", "/posts/"+vpost["id"].(string), nil, http.StatusNoContent)
}

// Concurrency rule 1 for posts: a post deleted while its media is being stored ends with nothing stored.
func TestRule_PostDeletedWhileProcessing(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, png := samples(t)
	k := we.newKol()
	post, tokens := we.kolPost(k, we.kolFolder(k, "vid"), "", 2, 1)
	id := post["id"].(string)
	if w := we.upload(tokens[0], mp4); w.Code != http.StatusNoContent {
		t.Fatalf("upload = %d", w.Code)
	}
	var once sync.Once
	we.static.OnPut = func(string) {
		once.Do(func() { we.kolDo(k, "DELETE", "/posts/"+id, nil, http.StatusNoContent) })
	}
	we.w.ProcessPost(context.Background(), we.parseUint(id))
	we.waitNoFiles(we.postPrefix(id))

	ipost, itokens := we.kolPost(k, we.kolFolder(k, "img"), "", 1, 2)
	iid := ipost["id"].(string)
	once = sync.Once{}
	we.static.OnPut = func(string) {
		once.Do(func() { we.kolDo(k, "DELETE", "/posts/"+iid, nil, http.StatusNoContent) })
	}
	expectTusErr(t, we.upload(itokens[0], png), http.StatusNotFound, "NOT_FOUND")
	we.static.OnPut = nil
	we.waitNoFiles(we.postPrefix(iid))
}

func TestRule_PostHideAndDelete(t *testing.T) {
	e := newEnv(t)
	k, other := e.newKol(), e.newKol()
	f := e.kolFolder(k, "f")
	post, _ := e.kolPost(k, f, "hello", 0, 0)
	id := post["id"].(string)
	st, out := e.do(call{method: "PUT", path: "/api/v1/kol/posts/" + id + "/hidden", token: k.token, body: map[string]bool{"hidden": true}})
	expectErr(t, st, out, http.StatusConflict, "INVALID_STATE") // it waits for its review
	e.pass(f)
	post = e.kolPostByFolder(k, f)
	u, late := e.createUser(), e.createUser()
	e.save(u.token, f)

	e.now = e.now.Add(time.Hour)
	hidden := e.kolDo(k, "PUT", "/posts/"+id+"/hidden", map[string]bool{"hidden": true}, http.StatusOK)
	if hidden["status"] != 6.0 || hidden["published_at"] != post["published_at"] {
		t.Fatalf("hidden = %v", hidden)
	}
	e.kolDo(k, "PUT", "/posts/"+id+"/hidden", map[string]bool{"hidden": true}, http.StatusOK) // idempotent
	if got := e.feedIDs("?kol_id=" + k.id); got != "" {
		t.Fatalf("feed shows a hidden post: %s", got)
	}
	st, out = e.save(late.token, f)
	expectErr(t, st, out, http.StatusConflict, "NOT_SAVABLE")
	st, out = e.save(u.token, f)
	expectSaved(t, st, out)
	shown := e.kolDo(k, "PUT", "/posts/"+id+"/hidden", map[string]bool{"hidden": false}, http.StatusOK)
	if shown["status"] != 5.0 || shown["published_at"] != post["published_at"] || e.feedIDs("?kol_id="+k.id) != id {
		t.Fatalf("shown again = %v, feed %s", shown, e.feedIDs("?kol_id="+k.id))
	}
	// Only published and hidden switch; the body must say which.
	pending, _ := e.kolPost(k, e.kolFolder(k, "g"), "", 1, 1)
	st, out = e.do(call{method: "PUT", path: "/api/v1/kol/posts/" + pending["id"].(string) + "/hidden", token: k.token, body: map[string]bool{"hidden": true}})
	expectErr(t, st, out, http.StatusConflict, "INVALID_STATE")
	st, out = e.do(call{method: "PUT", path: "/api/v1/kol/posts/" + id + "/hidden", token: k.token, body: map[string]any{}})
	expectErr(t, st, out, http.StatusBadRequest, "INVALID_ARGUMENT")
	for _, c := range []call{
		{method: "PUT", path: "/api/v1/kol/posts/" + id + "/hidden", token: other.token, body: map[string]bool{"hidden": true}},
		{method: "DELETE", path: "/api/v1/kol/posts/" + id, token: other.token},
		{method: "DELETE", path: "/api/v1/kol/posts/x", token: k.token},
	} {
		st, out := e.do(c)
		expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	}

	// Delete: gone from the feed, savers keep the folder, its media go, and the folder may be posted again.
	e.static.Seed(e.postPrefix(id)+"img/0-large.bin", []byte("x"), e.now)
	e.kolDo(k, "DELETE", "/posts/"+id, nil, http.StatusNoContent)
	if got := e.feedIDs("?kol_id=" + k.id); got != "" {
		t.Fatalf("feed after delete: %s", got)
	}
	if got := ids(e.list(u.token, "/api/v1/saves"), "folder_id"); got != f {
		t.Fatalf("saver lost the folder: %s", got)
	}
	e.waitNoFiles(e.postPrefix(id))
	st, out = e.do(call{method: "DELETE", path: "/api/v1/kol/posts/" + id, token: k.token})
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	e.kolPost(k, f, "second", 0, 0)
}

// The back office lists every status, the last published first; a post that is not published counts from its creation. A
// new video in its folder moves a post to the top, an edit and a pin do not.
func TestRule_KolPostList(t *testing.T) {
	e := newEnv(t)
	k, other := e.newKol(), e.newKol()
	var want []string
	for i := range 6 {
		if i%2 == 0 {
			e.now = e.now.Add(time.Second) // two posts in each second: the id decides between them
		}
		mt, n := 0, 0
		if i%2 == 1 {
			mt, n = 1, 1 // still uploading: the back office lists every status
		}
		p, _ := e.kolPost(k, e.kolFolder(k, "f"), "t", mt, n)
		want = append([]string{p["id"].(string)}, want...)
	}
	e.kolPost(other, e.kolFolder(other, "o"), "t", 0, 0)
	first, second := e.folderOfPost(want[5]), e.folderOfPost(want[3])
	e.pass(first)
	e.pass(second)
	e.now = e.now.Add(time.Second)
	e.addVideo(first, "new", 5)
	e.edit(k, want[3], "new text", 0, 0)
	e.pass(first)
	e.pass(second)
	want[2], want[3] = e.postOf(second), want[2] // the same time as before, and the later id now
	want = append([]string{want[5]}, want[:5]...)
	e.pin(k, want[2], true)
	var got []string
	cursor := ""
	for {
		st, out := e.do(call{method: "GET", path: "/api/v1/kol/posts?limit=2" + cursor, token: k.token})
		if st != http.StatusOK {
			t.Fatalf("list = %d %v", st, out)
		}
		for _, it := range out["items"].([]any) {
			got = append(got, it.(map[string]any)["id"].(string))
		}
		if out["next_cursor"] == nil {
			break
		}
		cursor = "&cursor=" + out["next_cursor"].(string)
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("posts %v, want %v", got, want)
	}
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
	stale, _ := we.kolPost(k, we.kolFolder(k, "stale"), "", 1, 2) // never finished uploading
	live, _ := we.kolPost(k, we.kolFolder(k, "live"), "t", 0, 0)
	queued, _ := we.kolPost(k, we.kolFolder(k, "queued"), "", 2, 1)
	we.exec(`UPDATE posts SET status = 2 WHERE id = ?`, queued["id"])
	staleID, liveID, queuedID := stale["id"].(string), live["id"].(string), queued["id"].(string)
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
	want := []string{we.postPrefix(liveID) + "img/0-large.bin", we.postPrefix(queuedID) + "video.mp4", wrongDir}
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
	post, tokens := we.kolPost(k, we.kolFolder(k, "f"), "", 2, 1)
	if w := we.upload(tokens[0], mp4); w.Code != http.StatusNoContent {
		t.Fatalf("upload = %d", w.Code)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { we.w.RunQueue(ctx); close(done) }()
	deadline := time.Now().Add(60 * time.Second)
	for we.postStatus(post["id"].(string)) == 2 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	<-done
	if st := we.postStatus(post["id"].(string)); st != 4 {
		t.Fatalf("status %d, want 4", st)
	}
}
