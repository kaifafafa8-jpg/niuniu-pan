package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media/mediatest"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/sign"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/transcode"
)

// These tests run the real transcoder (tus entry, ffmpeg, vips) against the API service's database, with
// in-memory buckets standing in for COS: the private bucket is shared with the API env.

type workerEnv struct {
	*env
	w      *transcode.Worker
	h      http.Handler
	public *mediatest.Bucket
}

func newWorkerEnv(t *testing.T) *workerEnv {
	e := newEnv(t)
	public := e.public
	w := &transcode.Worker{
		DB: testDB, Videos: e.videos, Public: public, ContentKey: testContentKey,
		UploadKey: sign.Key(testSignMaster, "upload"), PostDirKey: sign.Key(testSignMaster, "post-dir"),
		Dir: t.TempDir(), DriveHost: driveHost,
		DeleteOrphans: true, Now: func() time.Time { return e.now },
	}
	if err := w.Init(); err != nil {
		t.Fatal(err)
	}
	h, err := w.UploadHandler()
	if err != nil {
		t.Fatal(err)
	}
	return &workerEnv{env: e, w: w, h: h, public: public}
}

func (we *workerEnv) tus(method, path string, hdr map[string]string, body []byte) *httptest.ResponseRecorder {
	we.t.Helper()
	r := httptest.NewRequest(method, "http://upload."+driveHost+path, bytes.NewReader(body))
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
	if !strings.HasPrefix(loc, "https://upload."+driveHost+"/files/") {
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

// AC18: a KOL's upload goes through the transcoder to encrypted HLS and plays; the full version and the
// preview are the same stored segments, and each segment decrypts with the key and IV = its index.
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
	we.w.Process(context.Background(), we.parseUint(vid))
	videos := we.list(k.token, "/api/v1/kol/folders/"+f+"/videos")
	if videos[0]["status"] != 3.0 || videos[0]["duration_sec"] != 14.0 || videos[0]["size_bytes"] != float64(len(mp4)) {
		t.Fatalf("after transcode = %v", videos)
	}
	segs := we.videos.Keys(media.VideoPrefix(we.parseUint(vid)))
	if len(segs) != 7 {
		t.Fatalf("stored %v, want 7 segments of 2s", segs)
	}

	we.exec(`INSERT INTO posts (kol_id, folder_id, text, media_type, media_count, status, created_at) VALUES (?, ?, 't', 0, 0, 5, ?)`, k.id, f, we.now)
	u := we.createUser()
	if st, out := we.save(u.token, f); st != http.StatusOK {
		t.Fatalf("save %d %v", st, out)
	}
	preview := expectM3u8(t, we.fetch(we.playURL(u.token, vid, "preview")), 5) // the first 10s
	we.setExpiry(u.id, we.now.Add(48*time.Hour))
	full := expectM3u8(t, we.fetch(we.playURL(u.token, vid, "full")), 7)
	key := we.fetch(keyURLOf(t, full)).Body.Bytes()
	for n, segURL := range segmentsOf(full) {
		obj := strings.TrimPrefix(strings.SplitN(segURL, "?", 2)[0], "https://"+cdnHost+"/")
		if obj != media.SegmentObject(we.parseUint(vid), n) {
			t.Fatalf("segment %d URL %s", n, segURL)
		}
		if n < len(segmentsOf(preview)) && segmentsOf(preview)[n] != segURL {
			t.Fatalf("preview segment %d differs from full", n)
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
	pre := we.tus("OPTIONS", "/files/", map[string]string{"Origin": "https://kol." + driveHost, "Access-Control-Request-Method": "POST"}, nil)
	if pre.Header().Get("Access-Control-Allow-Origin") != "https://kol."+driveHost {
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
	if st := we.videoStatus(vid); st != 3 {
		t.Fatalf("status %d, want 3", st)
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
	deleted = deleteOnFirstPut(we.public, "posts", id)
	we.w.ProcessPost(context.Background(), we.parseUint(id))
	if keys := we.public.Keys(we.postPrefix(id)); !*deleted || len(keys) != 0 {
		t.Fatalf("post deleted %v, objects left %v", *deleted, keys)
	}

	// An image post: deleted once the image is stored, before it is counted.
	post, tokens = we.kolPost(k, we.kolFolder(k, "image post"), "", 1, 2)
	id = post["id"].(string)
	deleted = deleteOnFirstPut(we.public, "posts", id)
	expectTusErr(t, we.upload(tokens[0], png), http.StatusNotFound, "NOT_FOUND")
	if keys := we.public.Keys(we.postPrefix(id)); !*deleted || len(keys) != 0 {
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
	if st := we.videoStatus(vid); st != 3 {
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
	if st := we.videoStatus(vid); st != 3 {
		t.Fatalf("status %d, want 3", st)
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
	obj := strings.TrimPrefix(first, "https://"+staticHost+"/")
	if !strings.HasPrefix(obj, "kols/"+k.id+"/") || !bytes.HasPrefix(we.public.Get(obj), []byte("RIFF")) {
		t.Fatalf("avatar %s is not a stored webp", first)
	}
	// A new avatar gets a new name (no stale CDN cache) and the old file goes.
	if w := we.upload(token(), png); w.Code != http.StatusNoContent {
		t.Fatalf("second avatar = %d %s", w.Code, w.Body)
	}
	second := we.kolDo(k, "GET", "/me", nil, http.StatusOK)["avatar_url"].(string)
	if second == first || we.public.Get(obj) != nil {
		t.Fatalf("second avatar %s, old object still there: %v", second, we.public.Get(obj) != nil)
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
	we.public.Seed(media.AvatarObject(we.parseUint(k.id), "oldavatar"), []byte("x"), old)
	we.public.Seed(media.AvatarObject(we.parseUint(k.id), "current"), []byte("x"), old)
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
	} {
		if got := len(we.videos.Keys(prefix)); got != want {
			t.Fatalf("%s holds %d objects, want %d", prefix, got, want)
		}
	}
	if keys := we.public.Keys("kols/"); fmt.Sprint(keys) != fmt.Sprint([]string{media.AvatarObject(we.parseUint(k.id), "current")}) {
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
