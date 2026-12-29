package main

import (
	"bytes"
	"context"
	"encoding/base64"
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
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"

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
	e.exec("UPDATE versions SET status = 3 WHERE status = 2")
	db := newFaultDBAs(t, workerAccount(t))
	w := &transcode.Worker{
		DB: db.DB, Videos: e.videos, Static: e.static, ContentKey: testContentKey,
		UploadKey: sign.Key(testSignMaster, "upload"),
		Dir:       t.TempDir(), BackendHost: backendHost,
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
		Dir: old.Dir, BackendHost: old.BackendHost, DeleteOrphans: old.DeleteOrphans, Now: old.Now,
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
