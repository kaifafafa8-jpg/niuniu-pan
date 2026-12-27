package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"database/sql/driver"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media/mediatest"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/sign"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/transcode"
)

// These tests run the real transcoder (tus entry, ffmpeg, vips) against the API service's database, with
// in-memory buckets standing in for COS and OSS, shared with the API env.

type workerEnv struct {
	*env
	w  *transcode.Worker
	h  http.Handler
	db *faultDB // the transcoder's pool, for injecting database failures
}

func newWorkerEnv(t *testing.T) *workerEnv {
	e := newEnv(t)
	// Rows earlier tests left queued would be started by this test's queue: fail them first.
	e.exec("UPDATE videos SET status = 4 WHERE status = 2")
	e.exec("UPDATE posts SET status = 3 WHERE status = 2")
	db := newFaultDBAs(t, workerAccount(t))
	w := &transcode.Worker{
		DB: db.DB, Videos: e.videos, Static: e.static, ContentKey: testContentKey,
		UploadKey: sign.Key(testSignMaster, "upload"), PostDirKey: sign.Key(testSignMaster, "post-dir"),
		Dir: t.TempDir(), BackendHost: backendHost,
		DeleteOrphans: true, Now: func() time.Time { return e.now },
	}
	if err := w.Init(); err != nil {
		t.Fatal(err)
	}
	h, err := w.UploadHandler()
	if err != nil {
		t.Fatal(err)
	}
	return &workerEnv{env: e, w: w, h: h, db: db}
}

const workerName = "niuniu_test_worker"

// workerAccount is the transcoder's own account in the database, with the rights the README gives it.
func workerAccount(t *testing.T) *mysql.Config {
	t.Helper()
	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	grants := regexp.MustCompile(`(?m)^GRANT (.*) ON niuniu\.(\w+) TO worker;`).FindAllStringSubmatch(string(readme), -1)
	queries := []string{`CREATE USER IF NOT EXISTS ` + workerName + ` IDENTIFIED BY 'x'`, `REVOKE ALL PRIVILEGES, GRANT OPTION FROM ` + workerName}
	for _, g := range grants {
		queries = append(queries, `GRANT `+g[1]+` ON niuniu_test.`+g[2]+` TO `+workerName)
	}
	if len(grants) != 3 {
		t.Fatalf("the README grants %v", grants)
	}
	for _, q := range queries {
		if _, err := testDB.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	cfg := testCfg.Clone()
	cfg.User, cfg.Passwd = workerName, "x"
	return cfg
}

// restart starts a second transcoder on the same data directory, as after a crash or a deploy.
func (we *workerEnv) restart() *transcode.Worker {
	we.t.Helper()
	old := we.w
	w := &transcode.Worker{
		DB: old.DB, Videos: old.Videos, Static: old.Static, ContentKey: old.ContentKey, UploadKey: old.UploadKey,
		PostDirKey: old.PostDirKey, Dir: old.Dir, BackendHost: old.BackendHost, DeleteOrphans: old.DeleteOrphans, Now: old.Now,
	}
	if err := w.Init(); err != nil {
		we.t.Fatal(err)
	}
	return w
}

// runQueue runs w's queue until done reports true, then stops it; it fails the test after a minute.
func (we *workerEnv) runQueue(w *transcode.Worker, done func() bool) {
	we.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { w.RunQueue(ctx); close(stopped) }()
	for deadline := time.Now().Add(time.Minute); !done() && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	<-stopped
	if !done() {
		we.t.Fatal("the queue did not get there within a minute")
	}
}

// objects returns the objects under prefix with their bytes.
func objects(b *mediatest.Bucket, prefix string) map[string]string {
	out := map[string]string{}
	for _, k := range b.Keys(prefix) {
		out[k] = string(b.Get(k))
	}
	return out
}

// expectLocalEmpty checks that no job left local files behind.
func (we *workerEnv) expectLocalEmpty(dirs ...string) {
	we.t.Helper()
	for _, d := range dirs {
		if left, _ := os.ReadDir(filepath.Join(we.w.Dir, d)); len(left) != 0 {
			we.t.Fatalf("%s/ still holds %v", d, left)
		}
	}
}

func (we *workerEnv) tus(method, path string, hdr map[string]string, body []byte) *httptest.ResponseRecorder {
	we.t.Helper()
	// Cancelled once answered, as net/http does: tusd keeps two goroutines per request until then.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := httptest.NewRequestWithContext(ctx, method, "http://upload."+backendHost+path, bytes.NewReader(body))
	r.Header.Set("Tus-Resumable", "1.0.0")
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	we.h.ServeHTTP(w, r)
	return w
}

// create starts a tus upload of length bytes and returns the response (Location on success).
func (we *workerEnv) create(token string, length int) *httptest.ResponseRecorder {
	we.t.Helper()
	return we.tus("POST", "/files/", map[string]string{
		"Upload-Length":   strconv.Itoa(length),
		"Upload-Metadata": "token " + base64.StdEncoding.EncodeToString([]byte(token)),
	}, nil)
}

func (we *workerEnv) patch(location string, offset int, chunk []byte) *httptest.ResponseRecorder {
	we.t.Helper()
	u, _ := url.Parse(location)
	return we.tus("PATCH", u.Path, map[string]string{
		"Upload-Offset": strconv.Itoa(offset),
		"Content-Type":  "application/offset+octet-stream",
	}, chunk)
}

// upload sends data in two PATCHes (a resumed upload) and returns the final response.
func (we *workerEnv) upload(token string, data []byte) *httptest.ResponseRecorder {
	we.t.Helper()
	c := we.create(token, len(data))
	if c.Code != http.StatusCreated {
		we.t.Fatalf("tus create = %d %s", c.Code, c.Body)
	}
	loc := c.Header().Get("Location")
	// The test request is plain http, as behind Nginx; the browser page is https and needs an https Location.
	if !strings.HasPrefix(loc, "https://upload."+backendHost+"/files/") {
		we.t.Fatalf("tus Location = %q, want https://upload.%s/files/...", loc, driveHost)
	}
	half := len(data) / 2
	if p := we.patch(loc, 0, data[:half]); p.Code != http.StatusNoContent {
		we.t.Fatalf("tus patch 1 = %d %s", p.Code, p.Body)
	}
	if h := we.tus("HEAD", mustPath(we.t, loc), nil, nil); h.Header().Get("Upload-Offset") != strconv.Itoa(half) {
		we.t.Fatalf("tus head = %d offset %q", h.Code, h.Header().Get("Upload-Offset"))
	}
	return we.patch(loc, half, data[half:])
}

func mustPath(t *testing.T, location string) string {
	u, err := url.Parse(location)
	if err != nil {
		t.Fatal(err)
	}
	return u.Path
}

func expectTusErr(t *testing.T, w *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if w.Code != status || !strings.Contains(w.Body.String(), `"code":"`+code+`"`) {
		t.Fatalf("tus = %d %s, want %d %s", w.Code, w.Body, status, code)
	}
}

var sampleOnce sync.Once
var sampleVideo, sampleImage []byte

// samples makes, once per run, a 14s 320x240 mp4 with audio and a 64x48 png.
func samples(t *testing.T) ([]byte, []byte) {
	t.Helper()
	sampleOnce.Do(func() {
		dir, err := os.MkdirTemp("", "niuniu-samples")
		if err != nil {
			return
		}
		defer os.RemoveAll(dir)
		mp4, png := filepath.Join(dir, "s.mp4"), filepath.Join(dir, "s.png")
		if out, err := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=size=320x240:rate=25",
			"-f", "lavfi", "-i", "sine=frequency=440", "-t", "14", "-c:v", "libx264", "-c:a", "aac", mp4).CombinedOutput(); err != nil {
			fmt.Fprintln(os.Stderr, string(out))
			return
		}
		if out, err := exec.Command("vips", "black", png, "64", "48").CombinedOutput(); err != nil {
			fmt.Fprintln(os.Stderr, string(out))
			return
		}
		sampleVideo, _ = os.ReadFile(mp4)
		sampleImage, _ = os.ReadFile(png)
	})
	if sampleVideo == nil || sampleImage == nil {
		t.Fatal("cannot make samples: ffmpeg and vips are required (see README)")
	}
	return sampleVideo, sampleImage
}

func (we *workerEnv) videoStatus(id string) int {
	we.t.Helper()
	var st int
	if err := testDB.QueryRow(`SELECT status FROM videos WHERE id = ?`, id).Scan(&st); err != nil {
		we.t.Fatal(err)
	}
	return st
}

// AC18: a KOL's upload goes through the transcoder to encrypted HLS and a member plays it: every stored
// segment is listed, and each one decrypts with the key and IV = its index.
func TestAC18_UploadedVideoBecomesPlayableEncryptedHLS(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, _ := samples(t)
	k := we.newKol()
	f := we.kolFolder(k, "series")
	vid, up := we.kolVideo(k, f, int64(len(mp4)))
	if w := we.upload(up["token"].(string), mp4); w.Code != http.StatusNoContent {
		t.Fatalf("final patch = %d %s", w.Code, w.Body)
	}
	if st := we.videoStatus(vid); st != 2 {
		t.Fatalf("after upload status %d, want 2", st)
	}
	we.now = we.now.Add(2 * time.Hour) // spent in the queue
	we.w.Process(context.Background(), we.parseUint(vid))
	videos := we.list(k.token, "/api/v1/kol/folders/"+f+"/videos")
	if videos[0]["status"] != 5.0 || videos[0]["duration_sec"] != 14.0 || videos[0]["size_bytes"] != float64(len(mp4)) {
		t.Fatalf("after transcode = %v", videos)
	}
	segs := we.videos.Keys(media.VideoPrefix(we.parseUint(vid)))
	if len(segs) != 7 {
		t.Fatalf("stored %v, want 7 segments of 2s", segs)
	}

	we.kolPost(k, f, "t", 0, 0)
	we.now = we.now.Add(time.Hour) // spent waiting for a reviewer
	we.pass(f)
	u := we.createUser()
	we.setExpiry(u.id, we.now.Add(48*time.Hour))
	if st, out := we.save(u.token, f); st != http.StatusNoContent {
		t.Fatalf("save %d %v", st, out)
	}
	if v := we.list(u.token, "/api/v1/saves/"+f+"/videos")[0]; v["ready_at"] != rfc(we.now) || videos[0]["ready_at"] != nil {
		t.Fatalf("ready_at = %v for savers, %v for the KOL; want %s and none", v["ready_at"], videos[0]["ready_at"], rfc(we.now))
	}
	m3u8 := expectM3u8(t, we.fetch(we.playURL(u.token, vid)), 7)
	key := we.fetch(keyURLOf(t, m3u8)).Body.Bytes()
	for n, segURL := range segmentsOf(m3u8) {
		obj := strings.TrimPrefix(strings.SplitN(segURL, "?", 2)[0], "https://"+videoHost+"/")
		if obj != media.SegmentObject(we.parseUint(vid), n) {
			t.Fatalf("segment %d URL %s", n, segURL)
		}
		expectDecrypts(t, we.videos.Get(obj), key, n)
	}
	// The local original and job files are gone.
	for _, d := range []string{"originals", "work", "starts", "tus"} {
		if left, _ := os.ReadDir(filepath.Join(we.w.Dir, d)); len(left) != 0 {
			t.Fatalf("%s/ still holds %v", d, left)
		}
	}
}

// expectDecrypts checks a segment is AES-128-CBC under key with IV = big-endian n and decrypts to MPEG-TS.
func expectDecrypts(t *testing.T, ct, key []byte, n int) {
	t.Helper()
	block, err := aes.NewCipher(key)
	if err != nil || len(ct) == 0 || len(ct)%16 != 0 {
		t.Fatalf("segment %d: %d bytes, key %v", n, len(ct), err)
	}
	iv := make([]byte, 16)
	binary.BigEndian.PutUint64(iv[8:], uint64(n))
	pt := make([]byte, len(ct))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(pt, ct)
	pt = pt[:len(pt)-int(pt[len(pt)-1])] // PKCS#7
	if len(pt)%188 != 0 {
		t.Fatalf("segment %d: %d plaintext bytes is not whole TS packets", n, len(pt))
	}
	for i := 0; i < len(pt); i += 188 {
		if pt[i] != 0x47 {
			t.Fatalf("segment %d: packet %d has no sync byte", n, i/188)
		}
	}
	// The first packet decides whether the IV was right: CBC with a wrong IV garbles only the first block.
	if pid := binary.BigEndian.Uint16(pt[1:3]) & 0x1fff; pid != 0 && pid != 0x11 {
		t.Fatalf("segment %d: first packet PID %#x", n, pid)
	}
}

func TestRule_UploadToken(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, _ := samples(t)
	k := we.newKol()
	f := we.kolFolder(k, "f")
	vid, up := we.kolVideo(k, f, int64(len(mp4)))
	token := up["token"].(string)

	payload, sig, _ := strings.Cut(token, ".")
	raised := strings.Replace(string(mustB64(t, payload)), fmt.Sprint(len(mp4)), fmt.Sprint(len(mp4)*10), 1)
	tampered := base64.RawURLEncoding.EncodeToString([]byte(raised)) + "." + sig
	expectTusErr(t, we.create(tampered, len(mp4)*2), http.StatusForbidden, "SIGNATURE_INVALID")
	expectTusErr(t, we.create("", 1), http.StatusForbidden, "SIGNATURE_INVALID")
	expectTusErr(t, we.create(token, len(mp4)+1), http.StatusRequestEntityTooLarge, "MEDIA_INVALID")
	deferred := we.tus("POST", "/files/", map[string]string{"Upload-Defer-Length": "1",
		"Upload-Metadata": "token " + base64.StdEncoding.EncodeToString([]byte(token))}, nil)
	expectTusErr(t, deferred, http.StatusBadRequest, "INVALID_ARGUMENT")

	// A started upload cannot be continued or queried once its token expired.
	c := we.create(token, len(mp4))
	if c.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", c.Code, c.Body)
	}
	loc := c.Header().Get("Location")
	if p := we.patch(loc, 0, mp4[:100]); p.Code != http.StatusNoContent {
		t.Fatalf("patch = %d %s", p.Code, p.Body)
	}
	saved := we.now
	we.now = we.now.Add(24 * time.Hour)
	expectTusErr(t, we.patch(loc, 100, mp4[100:]), http.StatusForbidden, "SIGNATURE_INVALID")
	if h := we.tus("HEAD", mustPath(t, loc), nil, nil); h.Code != http.StatusForbidden {
		t.Fatalf("head after expiry = %d", h.Code)
	}
	// Neither a method override nor a trailing slash gets past the check.
	for _, m := range []string{"PATCH", "HEAD"} {
		w := we.tus("POST", mustPath(t, loc), map[string]string{"X-HTTP-Method-Override": m,
			"Upload-Offset": "100", "Content-Type": "application/offset+octet-stream"}, mp4[100:200])
		if w.Code < 400 {
			t.Fatalf("POST overridden to %s after expiry = %d", m, w.Code)
		}
	}
	for _, m := range []string{"PATCH", "HEAD"} {
		w := we.tus(m, mustPath(t, loc)+"/", map[string]string{"Upload-Offset": "100",
			"Content-Type": "application/offset+octet-stream"}, mp4[100:200])
		if w.Code != http.StatusForbidden {
			t.Fatalf("%s with trailing slash after expiry = %d", m, w.Code)
		}
	}
	expectTusErr(t, we.create(token, len(mp4)), http.StatusForbidden, "SIGNATURE_INVALID")
	we.now = saved

	// A new upload with the same token replaces the unfinished one: one partial file per target at most.
	if w := we.upload(token, mp4); w.Code != http.StatusNoContent {
		t.Fatalf("upload = %d %s", w.Code, w.Body)
	}
	expectTusErr(t, we.patch(loc, 100, mp4[100:]), http.StatusNotFound, "NOT_FOUND")
	if st := we.videoStatus(vid); st != 2 {
		t.Fatalf("status %d, want 2", st)
	}
	if _, err := os.Stat(filepath.Join(we.w.Dir, "originals", vid)); err != nil {
		t.Fatalf("queued video has no original: %v", err)
	}
	// The target must still be uploading.
	expectTusErr(t, we.create(token, len(mp4)), http.StatusConflict, "INVALID_STATE")
	gone, up2 := we.kolVideo(k, f, 10)
	we.kolDo(k, "DELETE", "/videos/"+gone, nil, http.StatusNoContent)
	expectTusErr(t, we.create(up2["token"].(string), 10), http.StatusNotFound, "NOT_FOUND")

	// The avatar limit comes from the token.
	avatarTok := we.kolDo(k, "POST", "/me/avatar-upload", nil, http.StatusOK)["upload"].(map[string]any)["token"].(string)
	expectTusErr(t, we.create(avatarTok, 2<<20+1), http.StatusRequestEntityTooLarge, "MEDIA_INVALID")

	// CORS answers only the KOL back office's origin; the user shell on the drive host never uploads.
	pre := we.tus("OPTIONS", "/files/", map[string]string{"Origin": "https://kol." + backendHost, "Access-Control-Request-Method": "POST"}, nil)
	if pre.Header().Get("Access-Control-Allow-Origin") != "https://kol."+backendHost {
		t.Fatalf("preflight from the back office = %d %v", pre.Code, pre.Header())
	}
	for _, origin := range []string{"https://evil.test", "https://" + driveHost} {
		pre = we.tus("OPTIONS", "/files/", map[string]string{"Origin": origin, "Access-Control-Request-Method": "POST"}, nil)
		if pre.Header().Get("Access-Control-Allow-Origin") != "" || pre.Code != http.StatusForbidden {
			t.Fatalf("preflight from %s = %d %v", origin, pre.Code, pre.Header())
		}
	}
}

func mustB64(t *testing.T, s string) []byte {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRule_UploadRejectsBadMedia(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	k := we.newKol()
	f := we.kolFolder(k, "f")
	vid, up := we.kolVideo(k, f, int64(len(png)))
	expectTusErr(t, we.upload(up["token"].(string), png), http.StatusUnsupportedMediaType, "MEDIA_INVALID")
	if st := we.videoStatus(vid); st != 4 {
		t.Fatalf("status %d, want 4 (failed: the KOL deletes and uploads again)", st)
	}
	text := []byte(strings.Repeat("not a video ", 100))
	vid, up = we.kolVideo(k, f, int64(len(text)))
	expectTusErr(t, we.upload(up["token"].(string), text), http.StatusUnsupportedMediaType, "MEDIA_INVALID")
	if left, _ := os.ReadDir(filepath.Join(we.w.Dir, "tus")); len(left) != 0 {
		t.Fatalf("tus/ still holds %v", left)
	}
}

// Odd source sizes must still encode: H.264 4:2:0 needs even dimensions.
func TestRule_TranscodesOddSizes(t *testing.T) {
	we := newWorkerEnv(t)
	odd := makeSample(t, "testsrc=size=241x323:rate=25", "3")
	k := we.newKol()
	vid, up := we.kolVideo(k, we.kolFolder(k, "f"), int64(len(odd)))
	if w := we.upload(up["token"].(string), odd); w.Code != http.StatusNoContent {
		t.Fatalf("upload = %d %s", w.Code, w.Body)
	}
	we.w.Process(context.Background(), we.parseUint(vid))
	if st := we.videoStatus(vid); st != 5 {
		t.Fatalf("status %d, want 5", st)
	}
}

func makeSample(t *testing.T, src, seconds string) []byte {
	t.Helper()
	out := filepath.Join(t.TempDir(), "s.mp4")
	if b, err := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", src, "-t", seconds,
		"-c:v", "libx264", "-pix_fmt", "yuv444p", out).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v %s", err, b)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Concurrency rule 1: a row deleted while the transcoder stores its output makes the conditional update
// affect 0 rows, and the transcoder removes what it stored. The rows are deleted with SQL, not through the
// API, whose own after-commit delete would otherwise do the cleanup and hide a transcoder that does not.
func TestRule_ConditionalUpdate(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, png := samples(t)
	k := we.newKol()
	deleteOnFirstPut := func(b *mediatest.Bucket, table, id string) *bool {
		var once sync.Once
		deleted := new(bool)
		b.OnPut = func(string) {
			once.Do(func() { // on an uploader goroutine: no t.Fatal here
				_, err := testDB.Exec(`DELETE FROM `+table+` WHERE id = ?`, id)
				*deleted = err == nil
				if err != nil {
					t.Error(err)
				}
			})
		}
		return deleted
	}

	// A folder video: deleted after its first segment is stored.
	vid, up := we.kolVideo(k, we.kolFolder(k, "video"), int64(len(mp4)))
	if w := we.upload(up["token"].(string), mp4); w.Code != http.StatusNoContent {
		t.Fatalf("upload = %d %s", w.Code, w.Body)
	}
	deleted := deleteOnFirstPut(we.videos, "videos", vid)
	we.w.Process(context.Background(), we.parseUint(vid))
	if keys := we.videos.Keys(media.VideoPrefix(we.parseUint(vid))); !*deleted || len(keys) != 0 {
		t.Fatalf("video deleted %v, segments left %v", *deleted, keys)
	}

	// A video post: deleted once its mp4 is stored.
	post, tokens := we.kolPost(k, we.kolFolder(k, "video post"), "", 2, 1)
	if w := we.upload(tokens[0], mp4); w.Code != http.StatusNoContent {
		t.Fatalf("upload = %d %s", w.Code, w.Body)
	}
	id := post["id"].(string)
	deleted = deleteOnFirstPut(we.static, "posts", id)
	we.w.ProcessPost(context.Background(), we.parseUint(id))
	if keys := we.static.Keys(we.postPrefix(id)); !*deleted || len(keys) != 0 {
		t.Fatalf("post deleted %v, objects left %v", *deleted, keys)
	}

	// An image post: deleted once the image is stored, before it is counted.
	post, tokens = we.kolPost(k, we.kolFolder(k, "image post"), "", 1, 2)
	id = post["id"].(string)
	deleted = deleteOnFirstPut(we.static, "posts", id)
	expectTusErr(t, we.upload(tokens[0], png), http.StatusNotFound, "NOT_FOUND")
	if keys := we.static.Keys(we.postPrefix(id)); !*deleted || len(keys) != 0 {
		t.Fatalf("post deleted %v, objects left %v", *deleted, keys)
	}
}

func TestRule_TranscodeRestartLimits(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, _ := samples(t)
	k := we.newKol()
	f := we.kolFolder(k, "f")
	queued := func() string {
		vid, up := we.kolVideo(k, f, int64(len(mp4)))
		if w := we.upload(up["token"].(string), mp4); w.Code != http.StatusNoContent {
			t.Fatalf("upload = %d %s", w.Code, w.Body)
		}
		return vid
	}

	// A shutdown mid-job (here: while segments are being stored) leaves the video queued and does not
	// count as a crash.
	vid := queued()
	starts := filepath.Join(we.w.Dir, "starts", vid)
	ctx, cancel := context.WithCancel(context.Background())
	var once sync.Once
	we.videos.OnPut = func(string) { once.Do(cancel) }
	we.w.Process(ctx, we.parseUint(vid))
	we.videos.OnPut = nil
	if st := we.videoStatus(vid); st != 2 {
		t.Fatalf("after shutdown status %d, want 2", st)
	}
	if b, _ := os.ReadFile(starts); string(b) != "0" {
		t.Fatalf("start counter after shutdown = %q, want 0", b)
	}
	// Two crashes are retried; the third start after them gives up (first run + two re-runs).
	os.WriteFile(starts, []byte("2"), 0o600)
	we.w.Process(context.Background(), we.parseUint(vid))
	if st := we.videoStatus(vid); st != 5 {
		t.Fatalf("third start: status %d, want 3", st)
	}
	vid = queued()
	os.WriteFile(filepath.Join(we.w.Dir, "starts", vid), []byte("3"), 0o600)
	we.w.Process(context.Background(), we.parseUint(vid))
	if st := we.videoStatus(vid); st != 4 {
		t.Fatalf("fourth start: status %d, want 4", st)
	}
	// After a restart, a queued video whose original is gone fails at once.
	vid = queued()
	os.Remove(filepath.Join(we.w.Dir, "originals", vid))
	we.w.Process(context.Background(), we.parseUint(vid))
	if st := we.videoStatus(vid); st != 4 {
		t.Fatalf("missing original: status %d, want 4", st)
	}
	if left, _ := os.ReadDir(filepath.Join(we.w.Dir, "starts")); len(left) != 0 {
		t.Fatalf("start counters left: %v", left)
	}
}

// The queue picks up what is in status 2 by itself, so a restarted transcoder resumes its work.
func TestRule_QueueResumesFromDatabase(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, _ := samples(t)
	k := we.newKol()
	vid, up := we.kolVideo(k, we.kolFolder(k, "f"), int64(len(mp4)))
	if w := we.upload(up["token"].(string), mp4); w.Code != http.StatusNoContent {
		t.Fatalf("upload = %d %s", w.Code, w.Body)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { we.w.RunQueue(ctx); close(done) }()
	deadline := time.Now().Add(60 * time.Second)
	for we.videoStatus(vid) == 2 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	<-done
	if st := we.videoStatus(vid); st != 5 {
		t.Fatalf("status %d, want 5", st)
	}
}

func TestAC17_AvatarUpload(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, png := samples(t)
	k := we.newKol()
	token := func() string {
		return we.kolDo(k, "POST", "/me/avatar-upload", nil, http.StatusOK)["upload"].(map[string]any)["token"].(string)
	}
	if w := we.upload(token(), png); w.Code != http.StatusNoContent {
		t.Fatalf("avatar = %d %s", w.Code, w.Body)
	}
	first := we.kolDo(k, "GET", "/me", nil, http.StatusOK)["avatar_url"].(string)
	if !strings.HasPrefix(objectOf(first), "kols/"+k.id+"/") || !bytes.HasPrefix(we.picture(first), []byte("RIFF")) {
		t.Fatalf("avatar %s is not a stored webp", first)
	}
	// A new avatar gets a new name (no stale CDN cache) and the old file goes.
	if w := we.upload(token(), png); w.Code != http.StatusNoContent {
		t.Fatalf("second avatar = %d %s", w.Code, w.Body)
	}
	second := we.kolDo(k, "GET", "/me", nil, http.StatusOK)["avatar_url"].(string)
	if second == first || we.picture(first) != nil {
		t.Fatalf("second avatar %s, old object still there: %v", second, we.picture(first) != nil)
	}
	// A file that is not a whitelisted image is refused and the avatar stays.
	tok := token()
	expectTusErr(t, we.upload(tok, mp4), http.StatusUnsupportedMediaType, "MEDIA_INVALID")
	if now := we.kolDo(k, "GET", "/me", nil, http.StatusOK)["avatar_url"]; now != second {
		t.Fatalf("avatar changed to %v", now)
	}
}

func TestRule_DailyCleanup(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	f := we.kolFolder(k, "f")
	start := we.now
	stale, _ := we.kolVideo(k, f, 10)
	playable := we.addPlayableVideo(f, 1)
	pid := we.parseUint(playable)
	old := start.Add(-48 * time.Hour)
	we.videos.Seed(media.SegmentObject(pid, 0), []byte("live"), old)
	we.videos.Seed(media.SegmentObject(999_000_001, 0), []byte("orphan"), old)
	we.videos.Seed(media.SegmentObject(999_000_001, 1), []byte("orphan"), old)
	we.videos.Seed(media.SegmentObject(999_000_002, 0), []byte("young orphan"), start.Add(20*time.Hour))
	we.videos.Seed("videos/not-a-video/0.ts", []byte("not ours to judge"), old)
	we.static.Seed(media.AvatarObject(we.parseUint(k.id), "oldavatar"), []byte("x"), old)
	we.static.Seed(media.AvatarObject(we.parseUint(k.id), "current"), []byte("x"), old)
	we.exec(`UPDATE kols SET avatar_key = 'current' WHERE id = ?`, k.id)
	queuedVid := we.addVideo(f, "q", 2)
	we.videos.Seed(media.SegmentObject(we.parseUint(queuedVid), 0), []byte("uploading"), old)
	tusLeft := filepath.Join(we.w.Dir, "tus", "abandoned")
	os.WriteFile(tusLeft, []byte("x"), 0o600)
	os.Chtimes(tusLeft, old, old)
	os.WriteFile(filepath.Join(we.w.Dir, "originals", "999000003"), []byte("x"), 0o600)

	we.now = start.Add(25 * time.Hour)
	we.w.DeleteOrphans = false // the first two weeks: log only
	we.w.Cleanup(context.Background())
	if len(we.videos.Keys(media.VideoPrefix(999_000_001))) != 2 {
		t.Fatal("log-only sweep deleted objects")
	}
	if st := we.videoStatus(stale); st != 4 {
		t.Fatalf("upload never finished: status %d, want 4", st)
	}
	if _, err := os.Stat(tusLeft); !os.IsNotExist(err) {
		t.Fatal("stale tus file kept")
	}
	if _, err := os.Stat(filepath.Join(we.w.Dir, "originals", "999000003")); !os.IsNotExist(err) {
		t.Fatal("original without a queued video kept")
	}

	we.w.DeleteOrphans = true
	we.w.Cleanup(context.Background())
	for prefix, want := range map[string]int{
		media.VideoPrefix(999_000_001):             0, // no row
		media.VideoPrefix(999_000_002):             1, // too young
		media.VideoPrefix(pid):                     1, // playable
		media.VideoPrefix(we.parseUint(queuedVid)): 1, // queued: may be uploading right now
		"videos/not-a-video/":                      1, // no video id: left alone
	} {
		if got := len(we.videos.Keys(prefix)); got != want {
			t.Fatalf("%s holds %d objects, want %d", prefix, got, want)
		}
	}
	if keys := we.static.Keys("kols/"); fmt.Sprint(keys) != fmt.Sprint([]string{media.AvatarObject(we.parseUint(k.id), "current")}) {
		t.Fatalf("avatars after sweep: %v, want only the current one", keys)
	}

	// Above the cap (1000 objects, even of a single video) nothing is deleted at all.
	for i := range 1001 {
		we.videos.Seed(media.SegmentObject(998_000_000, i), []byte("x"), old)
	}
	we.w.Cleanup(context.Background())
	if got := len(we.videos.Keys(media.VideoPrefix(998_000_000))); got != 1001 {
		t.Fatalf("sweep over the cap deleted %d objects", 1001-got)
	}
}

// queuedVideo uploads the sample to a new video of folder f and returns it queued (status 2).
func (we *workerEnv) queuedVideo(k kolAccount, f string) (string, uint64) {
	we.t.Helper()
	mp4, _ := samples(we.t)
	vid, up := we.kolVideo(k, f, int64(len(mp4)))
	if w := we.upload(up["token"].(string), mp4); w.Code != http.StatusNoContent {
		we.t.Fatalf("upload = %d %s", w.Code, w.Body)
	}
	return vid, we.parseUint(vid)
}

// expectRetried checks that a job interrupted by a failure that says nothing about its file is still
// queued with its original, and that the interrupted start did not count against the file.
func (we *workerEnv) expectRetried(vid string) {
	we.t.Helper()
	if st := we.videoStatus(vid); st != 2 {
		we.t.Fatalf("status %d, want 2 (queued for a retry)", st)
	}
	if _, err := os.Stat(filepath.Join(we.w.Dir, "originals", vid)); err != nil {
		we.t.Fatalf("original gone: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(we.w.Dir, "starts", vid)); string(b) != "0" {
		we.t.Fatalf("start counter %q, want 0", b)
	}
}

// B1: the queue reads its list before it marks a job running, so it can start a job again just after the
// job settled. That second start must leave the finished video and the finished post as they were.
func TestRule_SettledJobSurvivesRerun(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, _ := samples(t)
	k := we.newKol()
	vid, id := we.queuedVideo(k, we.kolFolder(k, "f"))
	we.w.Process(context.Background(), id)
	stored := objects(we.videos, media.VideoPrefix(id))
	we.w.Process(context.Background(), id)
	if st := we.videoStatus(vid); st != 5 || len(stored) != 7 || fmt.Sprint(objects(we.videos, media.VideoPrefix(id))) != fmt.Sprint(stored) {
		t.Fatalf("after a second start: status %d, %d segments before, %d now or changed", st, len(stored), len(we.videos.Keys(media.VideoPrefix(id))))
	}

	post, tokens := we.kolPost(k, we.kolFolder(k, "g"), "看视频", 2, 1)
	pid := post["id"].(string)
	if w := we.upload(tokens[0], mp4); w.Code != http.StatusNoContent {
		t.Fatalf("upload = %d %s", w.Code, w.Body)
	}
	we.w.ProcessPost(context.Background(), we.parseUint(pid))
	stored = objects(we.static, we.postPrefix(pid))
	we.w.ProcessPost(context.Background(), we.parseUint(pid))
	if st := we.postStatus(pid); st != 4 || len(stored) != 2 || fmt.Sprint(objects(we.static, we.postPrefix(pid))) != fmt.Sprint(stored) {
		t.Fatalf("after a second start: post status %d, %d objects before, %d now or changed", st, len(stored), len(we.static.Keys(we.postPrefix(pid))))
	}
	we.expectLocalEmpty("originals", "work", "starts")
}

// B1: the 2 -> 5 commits but its answer is lost on the way back. The video is transcoded: nothing of it may
// be deleted, and the next start only tidies up the local files.
func TestRule_LostCommitAnswerKeepsVideo(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	vid, id := we.queuedVideo(k, we.kolFolder(k, "f"))
	we.db.setFault(failOnce(statusUpdate("videos", 5), true))
	we.w.Process(context.Background(), id)
	we.db.setFault(nil)
	stored := objects(we.videos, media.VideoPrefix(id))
	if st := we.videoStatus(vid); st != 5 || len(stored) != 7 {
		t.Fatalf("status %d with %d segments, want 5 with 7", st, len(stored))
	}
	we.w.Process(context.Background(), id)
	if st := we.videoStatus(vid); st != 5 || fmt.Sprint(objects(we.videos, media.VideoPrefix(id))) != fmt.Sprint(stored) {
		t.Fatalf("after the next start: status %d, segments changed", st)
	}
	we.expectLocalEmpty("originals", "work", "starts")
}

// Concurrency rule 1 at the 2 -> 5 of a video and the 2 -> 4 of a post: when the update finds the row changed, what this run stored
// goes only if the row is gone (or failed); a row settled meanwhile keeps its objects, and so does a row
// whose status cannot be read. The row is changed with SQL, so the API's own after-commit delete plays no
// part.
func TestRule_CommitFindsRowChanged(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, _ := samples(t)
	k := we.newKol()
	f := we.kolFolder(k, "f")
	for _, c := range []struct {
		change     string
		unreadable bool
		left       int
	}{
		{"UPDATE videos SET status = 5 WHERE id = ?", false, 7},
		{"DELETE FROM videos WHERE id = ?", false, 0},
		{"DELETE FROM videos WHERE id = ?", true, 7},
	} {
		_, id := we.queuedVideo(k, f)
		var once sync.Once
		we.videos.OnPut = func(string) {
			once.Do(func() {
				if _, err := testDB.Exec(c.change, id); err != nil {
					t.Error(err)
				}
				if c.unreadable { // the next status read is the one after the 2 -> 5
					we.db.setFault(failOnce(statusRead("videos"), false))
				}
			})
		}
		we.w.Process(context.Background(), id)
		we.videos.OnPut = nil
		we.db.setFault(nil)
		if got := len(we.videos.Keys(media.VideoPrefix(id))); got != c.left {
			t.Fatalf("%s during the run (status unreadable: %v): %d segments left, want %d", c.change, c.unreadable, got, c.left)
		}
	}
	for _, c := range []struct {
		change string
		left   int
	}{
		{"UPDATE posts SET status = 4 WHERE id = ?", 2},
		{"DELETE FROM posts WHERE id = ?", 0},
	} {
		post, tokens := we.kolPost(k, we.kolFolder(k, "p"+c.change[:6]), "看视频", 2, 1)
		pid := post["id"].(string)
		if w := we.upload(tokens[0], mp4); w.Code != http.StatusNoContent {
			t.Fatalf("upload = %d %s", w.Code, w.Body)
		}
		we.static.OnPut = func(string) {
			if _, err := testDB.Exec(c.change, pid); err != nil {
				t.Error(err)
			}
		}
		we.w.ProcessPost(context.Background(), we.parseUint(pid))
		we.static.OnPut = nil
		if got := len(we.static.Keys(we.postPrefix(pid))); got != c.left {
			t.Fatalf("%s during the run: %d objects left, want %d", c.change, got, c.left)
		}
	}
}

// A file ffprobe accepts but the encoder refuses (here a width libx264 cannot encode; ffmpeg exits 187)
// fails at its first start, instead of being retried at every poll and blocking the queue.
func TestRule_EncoderRejectionFailsJob(t *testing.T) {
	we := newWorkerEnv(t)
	wide := filepath.Join(t.TempDir(), "wide.mkv")
	if b, err := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "color=size=16400x16:rate=5", "-t", "1",
		"-c:v", "ffv1", wide).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v %s", err, b)
	}
	data, err := os.ReadFile(wide)
	if err != nil {
		t.Fatal(err)
	}
	k := we.newKol()
	vid, up := we.kolVideo(k, we.kolFolder(k, "f"), int64(len(data)))
	if w := we.upload(up["token"].(string), data); w.Code != http.StatusNoContent {
		t.Fatalf("upload = %d %s", w.Code, w.Body)
	}
	we.w.Process(context.Background(), we.parseUint(vid))
	if st := we.videoStatus(vid); st != 4 {
		t.Fatalf("status %d after the first start, want 4", st)
	}
	we.expectLocalEmpty("originals", "work", "starts")
}

// A probe that crashes on an upload ends the upload (INTERNAL): it is not kept for a retry, which would
// re-run the crash at every poll for a day.
func TestRule_ProbeCrashEndsUpload(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, _ := samples(t)
	k := we.newKol()
	vid, up := we.kolVideo(k, we.kolFolder(k, "f"), int64(len(mp4)))
	bin := t.TempDir()
	runs := filepath.Join(bin, "runs")
	if err := os.WriteFile(filepath.Join(bin, "ffprobe"), []byte("#!/bin/sh\necho >> "+runs+"\nkill -KILL $$\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	expectTusErr(t, we.upload(up["token"].(string), mp4), http.StatusInternalServerError, "INTERNAL")
	if b, _ := os.ReadFile(runs); len(b) != 1 {
		t.Fatalf("probe ran %d times, want 1", len(b))
	}
	if st := we.videoStatus(vid); st != 1 {
		t.Fatalf("status %d, want 1", st)
	}
	we.expectLocalEmpty("tus", "originals") // a kept (pending) upload keeps its files here
}

// A tool that dies by a signal is a crash: the job is retried, but every crash counts, so a file that
// crashes the tool fails after the first run and the two re-runs (contract) instead of looping forever.
func TestRule_ToolCrashCountsAgainstRestarts(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	vid, id := we.queuedVideo(k, we.kolFolder(k, "f"))
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "ffmpeg"), []byte("#!/bin/sh\nkill -KILL $$\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	for n := 1; n <= 3; n++ {
		we.w.Process(context.Background(), id)
		b, _ := os.ReadFile(filepath.Join(we.w.Dir, "starts", vid))
		if st := we.videoStatus(vid); st != 2 || string(b) != strconv.Itoa(n) {
			t.Fatalf("crash %d: status %d, start counter %q", n, st, b)
		}
	}
	we.w.Process(context.Background(), id)
	if st := we.videoStatus(vid); st != 4 {
		t.Fatalf("fourth start: status %d, want 4", st)
	}
}

// A failed storage upload or database write says nothing about the file: the video stays queued with its
// original, the start does not count against the file, and the next start finishes the job.
func TestRule_TransientFailureRetriesJob(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	f := we.kolFolder(k, "f")

	vid, id := we.queuedVideo(k, f)
	var failed atomic.Bool
	we.videos.PutErr = func(key string) error {
		if key == media.SegmentObject(id, 3) && failed.CompareAndSwap(false, true) {
			return errors.New("cos: request timed out")
		}
		return nil
	}
	we.w.Process(context.Background(), id)
	we.expectRetried(vid)
	we.w.Process(context.Background(), id)
	if st := we.videoStatus(vid); st != 5 || len(we.videos.Keys(media.VideoPrefix(id))) != 7 {
		t.Fatalf("retry: status %d, %d segments", st, len(we.videos.Keys(media.VideoPrefix(id))))
	}

	vid, id = we.queuedVideo(k, f)
	we.db.setFault(failOnce(statusUpdate("videos", 5), false))
	we.w.Process(context.Background(), id)
	we.db.setFault(nil)
	we.expectRetried(vid)
	we.w.Process(context.Background(), id)
	if st := we.videoStatus(vid); st != 5 {
		t.Fatalf("retry: status %d, want 5", st)
	}
}

// A job interrupted by a lasting outage waits for the next poll instead of starting again at once, so the
// outage does not spin the queue; once the database is back the job finishes.
func TestRule_QueueRetriesAtNextPoll(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	vid, _ := we.queuedVideo(k, we.kolFolder(k, "f"))
	var attempts atomic.Int32
	var down atomic.Bool
	down.Store(true)
	read := statusRead("videos")
	we.db.setFault(func(q string, args []driver.NamedValue) (bool, error) {
		if !read(q, args) || !down.Load() {
			return true, nil
		}
		attempts.Add(1) // every start of the job reads its status first
		return false, errConnLost
	})
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { we.w.RunQueue(ctx); close(stopped) }()
	defer func() { cancel(); <-stopped }()
	for deadline := time.Now().Add(time.Minute); attempts.Load() == 0 && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond) // the upload's own kick may still be waiting and start it once more
	before := attempts.Load()
	time.Sleep(time.Second) // an immediate restart would fail again within microseconds
	if n := attempts.Load(); n != before || n > 2 {
		t.Fatalf("%d starts, %d of them in the last second; want no start until the next poll", n, n-before)
	}
	down.Store(false)
	we.w.Kick()
	for deadline := time.Now().Add(time.Minute); we.videoStatus(vid) != 5 && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	if st := we.videoStatus(vid); st != 5 {
		t.Fatalf("after the database came back: status %d, want 5", st)
	}
}

// A database failure while an upload finishes must not lose the uploaded file: the client is told to try
// again, its resume finds the upload complete, and the transcoder finishes it later, after a restart too.
func TestRule_UploadFinishSurvivesDatabaseFailure(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, _ := samples(t)
	k := we.newKol()
	f := we.kolFolder(k, "f")

	// The 1 -> 2 commits and its answer is lost, but the re-read sees it: the upload is done.
	vid, up := we.kolVideo(k, f, int64(len(mp4)))
	we.db.setFault(failOnce(statusUpdate("videos", 2), true))
	if w := we.upload(up["token"].(string), mp4); w.Code != http.StatusNoContent {
		t.Fatalf("upload = %d %s", w.Code, w.Body)
	}
	we.db.setFault(nil)
	if st := we.videoStatus(vid); st != 2 {
		t.Fatalf("status %d, want 2", st)
	}
	we.expectLocalEmpty("tus")
	we.w.Process(context.Background(), we.parseUint(vid))

	// An earlier 1 -> 2 whose answer was lost commits only now, just before this one: the row is already 2.
	vid, up = we.kolVideo(k, f, int64(len(mp4)))
	update := statusUpdate("videos", 2)
	we.db.setFault(func(q string, args []driver.NamedValue) (bool, error) {
		if update(q, args) {
			if _, err := testDB.Exec(`UPDATE videos SET status = 2 WHERE id = ?`, vid); err != nil {
				t.Error(err)
			}
		}
		return true, nil
	})
	if w := we.upload(up["token"].(string), mp4); w.Code != http.StatusNoContent {
		t.Fatalf("upload = %d %s", w.Code, w.Body)
	}
	we.db.setFault(nil)
	we.w.Process(context.Background(), we.parseUint(vid))
	if st := we.videoStatus(vid); st != 5 {
		t.Fatalf("status %d, want 5 (the original must be kept for the queue)", st)
	}

	// The 1 -> 2 commits, but its answer and the re-read both fail: the queue must find the original.
	vid, up = we.kolVideo(k, f, int64(len(mp4)))
	we.db.setFault(faults(failOnce(statusUpdate("videos", 2), true), failOnce(statusRead("videos"), false)))
	expectTusErr(t, we.upload(up["token"].(string), mp4), http.StatusInternalServerError, "INTERNAL")
	we.db.setFault(nil)
	if st := we.videoStatus(vid); st != 2 {
		t.Fatalf("status %d, want 2", st)
	}
	we.w.Process(context.Background(), we.parseUint(vid))
	if st := we.videoStatus(vid); st != 5 {
		t.Fatalf("after transcode: status %d, want 5", st)
	}
	// The kept upload is cleared at the next poll, once the queue sees its video is past uploading.
	we.runQueue(we.w, func() bool { left, _ := os.ReadDir(filepath.Join(we.w.Dir, "tus")); return len(left) == 0 })
	we.expectLocalEmpty("tus", "originals", "work", "starts")

	// The 1 -> 2 never reaches the database.
	vid, up = we.kolVideo(k, f, int64(len(mp4)))
	c := we.create(up["token"].(string), len(mp4))
	if c.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", c.Code, c.Body)
	}
	loc := c.Header().Get("Location")
	we.db.setFault(failOnce(statusUpdate("videos", 2), false))
	expectTusErr(t, we.patch(loc, 0, mp4), http.StatusInternalServerError, "INTERNAL")
	we.db.setFault(nil)
	if h := we.tus("HEAD", mustPath(t, loc), nil, nil); h.Code != http.StatusOK || h.Header().Get("Upload-Offset") != strconv.Itoa(len(mp4)) {
		t.Fatalf("resume = %d offset %q, want the upload complete", h.Code, h.Header().Get("Upload-Offset"))
	}
	if st := we.videoStatus(vid); st != 1 {
		t.Fatalf("status %d, want 1", st)
	}
	// The transcoder restarts before its next poll; the new one finishes the upload and transcodes it.
	w2 := we.restart()
	we.runQueue(w2, func() bool { return we.videoStatus(vid) == 5 })
	we.expectLocalEmpty("tus", "originals", "work", "starts")
}

// A post image whose storage upload failed is finished later as well: the client's resume finds the upload
// complete, so nobody else would.
func TestRule_ImageFinishRetriedAfterStorageFailure(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	k := we.newKol()
	post, tokens := we.kolPost(k, we.kolFolder(k, "f"), "看图", 1, 1)
	pid := post["id"].(string)
	var failed atomic.Bool
	we.static.PutErr = func(key string) error { // the large size is stored by then
		if strings.HasSuffix(key, "-small.bin") && failed.CompareAndSwap(false, true) {
			return errors.New("oss: request timed out")
		}
		return nil
	}
	expectTusErr(t, we.upload(tokens[0], png), http.StatusInternalServerError, "INTERNAL")
	if st := we.postStatus(pid); st != 1 {
		t.Fatalf("status %d, want 1", st)
	}
	we.runQueue(we.w, func() bool { return we.postStatus(pid) == 4 })
	we.expectLocalEmpty("tus")
}

// A pending upload whose data file is gone (the daily cleanup, or a crash in the middle of it) is dropped at
// the next poll, not judged: the post stays uploading and the KOL can upload that image again.
func TestPendingUploadWithoutFileIsDropped(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	k := we.newKol()
	post, tokens := we.kolPost(k, we.kolFolder(k, "f"), "看图", 1, 1)
	pid := post["id"].(string)
	we.static.PutErr = func(string) error { return errors.New("oss: request timed out") }
	expectTusErr(t, we.upload(tokens[0], png), http.StatusInternalServerError, "INTERNAL")
	we.static.PutErr = nil
	infos, _ := filepath.Glob(filepath.Join(we.w.Dir, "tus", "*.info"))
	if len(infos) != 1 {
		t.Fatalf("%d pending uploads on disk, want 1", len(infos))
	}
	if err := os.Remove(strings.TrimSuffix(infos[0], ".info")); err != nil {
		t.Fatal(err)
	}
	we.runQueue(we.w, func() bool { left, _ := os.ReadDir(filepath.Join(we.w.Dir, "tus")); return len(left) == 0 })
	if st := we.postStatus(pid); st != 1 {
		t.Fatalf("status %d, want 1", st)
	}
	if w := we.upload(tokens[0], png); w.Code != http.StatusNoContent {
		t.Fatalf("upload again = %d %s", w.Code, w.Body)
	}
	if st := we.postStatus(pid); st != 4 {
		t.Fatalf("after uploading again: status %d, want 4", st)
	}
}
