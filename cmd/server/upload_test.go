package main

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
)

// v1.2-5: a tus creation that already carries data is refused, so every byte goes through the PATCH checks.
func TestRule_UploadCreationWithDataRefused(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	k := we.newKol()
	_, tokens := we.kolPost(k, we.kolFolder(k, "f"), "", 1, 1)
	expectTusErr(t, we.tus("POST", "/files/", map[string]string{
		"Upload-Length":   strconv.Itoa(len(png)),
		"Upload-Metadata": "token " + base64.StdEncoding.EncodeToString([]byte(tokens[0])),
		"Content-Type":    "application/offset+octet-stream",
	}, png), http.StatusBadRequest, "INVALID_ARGUMENT")
}

// v1.2-5: a new upload for the same target replaces the unfinished one at once: the old one answers 404
// to a query and to a chunk that would not finish it, while the new one is still under way.
func TestRule_NewUploadReplacesOld(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	k := we.newKol()
	post, tokens := we.kolPost(k, we.kolFolder(k, "f"), "", 1, 1)
	old := we.create(tokens[0], len(png)).Header().Get("Location")
	if w := we.patch(old, 0, png[:10]); w.Code != http.StatusNoContent {
		t.Fatalf("old upload = %d %s", w.Code, w.Body)
	}
	c := we.create(tokens[0], len(png))
	if c.Code != http.StatusCreated {
		t.Fatalf("new upload = %d %s", c.Code, c.Body)
	}
	if h := we.tus("HEAD", mustPath(t, old), nil, nil); h.Code != http.StatusNotFound {
		t.Fatalf("HEAD old upload = %d, want 404", h.Code)
	}
	expectTusErr(t, we.patch(old, 10, png[10:20]), http.StatusNotFound, "NOT_FOUND")
	if w := we.patch(c.Header().Get("Location"), 0, png); w.Code != http.StatusNoContent {
		t.Fatalf("new upload = %d %s", w.Code, w.Body)
	}
	if st := we.postStatus(post["id"].(string)); st != 5 {
		t.Fatalf("post status %d, want 5", st)
	}
}

// An image post is counted under its row lock ("图片帖什么时候算传齐"): when two images finish at once,
// the second to take the lock sees both files and publishes.
func TestRule_ImagesCountedUnderPostLock(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	k := we.newKol()
	post, tokens := we.kolPost(k, we.kolFolder(k, "f"), "", 1, 2)
	id := post["id"].(string)
	loc := we.create(tokens[1], len(png)).Header().Get("Location")
	// Image 0 finishing: holds the post row (FOR SHARE is enough to block FOR UPDATE, and also catches a
	// FOR SHARE in its place), stores its file, commits.
	tx, err := testDB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var locked uint64
	if err := tx.QueryRow(`SELECT id FROM posts WHERE id = ? FOR SHARE`, id).Scan(&locked); err != nil {
		t.Fatal(err)
	}
	stored := make(chan struct{})
	var once sync.Once
	we.public.OnPut = func(string) { once.Do(func() { close(stored) }) }
	done := make(chan int, 1)
	go func() { done <- we.patch(loc, 0, png).Code }()
	// Image 1 is converted and stored before the lock is taken; only the wait after that is the lock's.
	select {
	case <-stored:
	case code := <-done:
		t.Fatalf("image 1 = %d before it was stored", code)
	}
	select {
	case code := <-done:
		t.Fatalf("image 1 finished with %d while the post was locked", code)
	case <-time.After(300 * time.Millisecond):
	}
	we.public.Seed(media.PostImageObject(we.postPrefix(id), 0), []byte("webp"), we.now)
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if code := <-done; code != http.StatusNoContent || we.postStatus(id) != 5 {
		t.Fatalf("image 1 = %d, post status %d, want 204 and 5", code, we.postStatus(id))
	}
}

// v1.2-7: post images are shrunk to a longest side of 2048 and avatars to 512, never enlarged, and every
// image loses its metadata (EXIF may carry the shooter's GPS position).
func TestRule_ImagesResizedAndStripped(t *testing.T) {
	we := newWorkerEnv(t)
	_, small := samples(t) // 64x48
	wide := makeImage(t, "wide.png", 3000, 1000)
	exif := withExif(t, makeImage(t, "exif.jpg", 40, 30), "GPS-SECRET")
	k := we.newKol()
	f := we.kolFolder(k, "f")
	post, tokens := we.kolPost(k, f, "", 1, 3)
	for i, img := range [][]byte{wide, exif, small} {
		if w := we.upload(tokens[i], img); w.Code != http.StatusNoContent {
			t.Fatalf("image %d = %d %s", i, w.Code, w.Body)
		}
	}
	prefix := we.postPrefix(post["id"].(string))
	stored := func(n int) []byte { return we.public.Get(media.PostImageObject(prefix, n)) }
	if w, h := imageSize(t, stored(0)); w != 2048 || h < 682 || h > 683 {
		t.Fatalf("3000x1000 stored as %dx%d, want 2048 wide", w, h)
	}
	if bytes.Contains(stored(1), []byte("GPS-SECRET")) {
		t.Fatal("stored image keeps the source's EXIF")
	}
	if w, h := imageSize(t, stored(2)); w != 64 || h != 48 {
		t.Fatalf("64x48 stored as %dx%d, want it unchanged", w, h)
	}

	avatar := we.kolDo(k, "POST", "/me/avatar-upload", nil, http.StatusOK)["upload"].(map[string]any)["token"].(string)
	if w := we.upload(avatar, withExif(t, makeImage(t, "avatar.jpg", 1000, 600), "GPS-SECRET")); w.Code != http.StatusNoContent {
		t.Fatalf("avatar = %d %s", w.Code, w.Body)
	}
	url := we.kolDo(k, "GET", "/me", nil, http.StatusOK)["avatar_url"].(string)
	img := we.public.Get(strings.TrimPrefix(url, "https://"+staticHost+"/"))
	if w, h := imageSize(t, img); w != 512 || h < 307 || h > 308 {
		t.Fatalf("1000x600 avatar stored as %dx%d, want 512 wide", w, h)
	}
	if bytes.Contains(img, []byte("GPS-SECRET")) {
		t.Fatal("stored avatar keeps the source's EXIF")
	}
}

// Images over 50 megapixels (422) and formats outside jpg/png/webp/heic (415) are refused, failing the post;
// one of exactly 50 megapixels goes through.
func TestRule_ImageLimits(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	for _, c := range []struct {
		name   string
		img    []byte
		status int
	}{
		{"huge.png", makeImage(t, "huge.png", 10000, 5001), http.StatusUnprocessableEntity},
		{"tiny.tif", makeImage(t, "tiny.tif", 16, 16), http.StatusUnsupportedMediaType},
		{"limit.png", makeImage(t, "limit.png", 10000, 5000), http.StatusNoContent}, // exactly 50 million
	} {
		post, tokens := we.kolPost(k, we.kolFolder(k, c.name), "", 1, 1)
		w, want := we.upload(tokens[0], c.img), 3
		if c.status == http.StatusNoContent {
			if w.Code != c.status {
				t.Fatalf("%s = %d %s", c.name, w.Code, w.Body)
			}
			want = 5
		} else {
			expectTusErr(t, w, c.status, "MEDIA_INVALID")
		}
		if st := we.postStatus(post["id"].(string)); st != want {
			t.Fatalf("%s: post status %d, want %d", c.name, st, want)
		}
	}
}

// makeImage writes a black image of the given size; the file extension picks the format.
func makeImage(t *testing.T, name string, w, h int) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if out, err := exec.Command("vips", "black", path, strconv.Itoa(w), strconv.Itoa(h)).CombinedOutput(); err != nil {
		t.Fatalf("vips black: %v %s", err, out)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// withExif puts an EXIF segment whose image description is marker right after the jpeg's SOI.
func withExif(t *testing.T, jpg []byte, marker string) []byte {
	t.Helper()
	if !bytes.HasPrefix(jpg, []byte{0xFF, 0xD8}) {
		t.Fatal("not a jpeg")
	}
	be := binary.BigEndian
	tiff := []byte("MM\x00\x2A")
	tiff = be.AppendUint32(tiff, 8)      // IFD0 offset
	tiff = be.AppendUint16(tiff, 1)      // one entry
	tiff = be.AppendUint16(tiff, 0x010E) // ImageDescription
	tiff = be.AppendUint16(tiff, 2)      // ASCII
	tiff = be.AppendUint32(tiff, uint32(len(marker)+1))
	tiff = be.AppendUint32(tiff, 26) // value offset: 8 + 2 + 12 + 4
	tiff = be.AppendUint32(tiff, 0)  // no next IFD
	tiff = append(append(tiff, marker...), 0)
	payload := append([]byte("Exif\x00\x00"), tiff...)
	seg := be.AppendUint16([]byte{0xFF, 0xE1}, uint16(len(payload)+2))
	// vips copies this EXIF into the webp unless told to strip it, so the marker check is not vacuous.
	return append(append(append([]byte{0xFF, 0xD8}, seg...), payload...), jpg[2:]...)
}

func imageSize(t *testing.T, img []byte) (int, int) {
	t.Helper()
	if img == nil {
		t.Fatal("image not stored")
	}
	path := filepath.Join(t.TempDir(), "img")
	if err := os.WriteFile(path, img, 0o600); err != nil {
		t.Fatal(err)
	}
	dim := func(field string) int {
		out, err := exec.Command("vipsheader", "-f", field, path).Output()
		if err != nil {
			t.Fatalf("vipsheader: %v", err)
		}
		n, err := strconv.Atoi(strings.TrimSpace(string(out)))
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	return dim("width"), dim("height")
}

// A chunk sent to an upload while a new upload of the same target replaces it either lands before the
// replacement (204) or is refused with the contract's NOT_FOUND; it never gets a bare 500, nor anything
// naming the transcoder's local files.
func TestRule_ReplacedUploadRaceIsNotFound(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	k := we.newKol()
	_, tokens := we.kolPost(k, we.kolFolder(k, "f"), "", 1, 1)
	for i := range 300 {
		c := we.create(tokens[0], len(png))
		if c.Code != http.StatusCreated {
			t.Fatalf("round %d: create = %d %s", i, c.Code, c.Body)
		}
		old := c.Header().Get("Location")
		var wg sync.WaitGroup
		wg.Add(1)
		go func() { defer wg.Done(); we.create(tokens[0], len(png)) }()
		time.Sleep(time.Duration(i%40) * 25 * time.Microsecond)
		w := we.patch(old, 0, png[:10])
		wg.Wait()
		body := w.Body.String()
		if strings.Contains(body, we.w.Dir) || w.Code != http.StatusNoContent && !(w.Code == http.StatusNotFound && strings.Contains(body, `"code":"NOT_FOUND"`)) {
			t.Fatalf("round %d: chunk to a replaced upload = %d %q", i, w.Code, body)
		}
	}
}

// A file error inside tusd (here: the upload's data file or the tus directory is not what it expects, as
// a full or broken disk would be) is the contract's INTERNAL, on a chunk and on a creation; the error
// text, which names the transcoder's local files, stays in the log.
func TestRule_TusFileErrorIsInternal(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	_, tokens := we.kolPost(k, we.kolFolder(k, "f"), "", 1, 1)
	logs := captureLog(t)
	expectHidden := func(what string, w *httptest.ResponseRecorder) {
		t.Helper()
		if strings.Contains(w.Body.String(), we.w.Dir) {
			t.Fatalf("%s: answer names the local files: %s", what, w.Body)
		}
		expectTusErr(t, w, http.StatusInternalServerError, "INTERNAL")
		if line := lastLine(logs, "level=ERROR msg=tus "); !strings.Contains(line, we.w.Dir) {
			t.Fatalf("%s: logged %q, want the error text", what, line)
		}
		logs.Reset()
	}
	c := we.create(tokens[0], 1<<20)
	if c.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", c.Code, c.Body)
	}
	loc := c.Header().Get("Location")
	data := filepath.Join(we.w.Dir, "tus", filepath.Base(mustPath(t, loc)))
	if err := os.Remove(data); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(data, 0o700); err != nil { // stat still works; opening it for writing does not
		t.Fatal(err)
	}
	fi, err := os.Stat(data)
	if err != nil {
		t.Fatal(err)
	}
	expectHidden("chunk", we.patch(loc, int(fi.Size()), []byte("0123456789")))

	dir := filepath.Join(we.w.Dir, "tus")
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, nil, 0o600); err != nil { // no directory to create the upload in
		t.Fatal(err)
	}
	expectHidden("creation", we.create(tokens[0], 10))
}

// Over real connections, a chunk stalled mid-body lets go of its upload as soon as a query for the same
// upload arrives: tusd interrupts it through the connection's read deadline, which it reaches through
// the Unwrap of every ResponseWriter wrapped around it. Without that the query waits for tusd's lock
// timeout (20s) and fails with 500.
func TestRule_StalledChunkYieldsToQuery(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	k := we.newKol()
	_, tokens := we.kolPost(k, we.kolFolder(k, "f"), "", 1, 1)
	srv := httptest.NewServer(we.h)
	defer srv.Close()
	c := we.create(tokens[0], len(png))
	if c.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", c.Code, c.Body)
	}
	path := mustPath(t, c.Header().Get("Location"))
	send := func(method string, body io.Reader, hdr map[string]string) (*http.Response, error) {
		r, err := http.NewRequest(method, srv.URL+path, body)
		if err != nil {
			return nil, err
		}
		r.Host = "upload." + driveHost
		r.Header.Set("Tus-Resumable", "1.0.0")
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		if body != nil {
			r.ContentLength = int64(len(png))
		}
		return srv.Client().Do(r)
	}
	pr, pw := io.Pipe()
	defer pw.Close()
	patched := make(chan error, 1)
	go func() {
		resp, err := send("PATCH", pr, map[string]string{"Upload-Offset": "0", "Content-Type": "application/offset+octet-stream"})
		if err == nil {
			resp.Body.Close()
		}
		patched <- err
	}()
	if _, err := pw.Write(png[:10]); err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(we.w.Dir, "tus", filepath.Base(path))
	for start := time.Now(); ; time.Sleep(5 * time.Millisecond) {
		if fi, err := os.Stat(data); err == nil && fi.Size() == 10 {
			break // tusd is inside the chunk, holding the upload
		}
		if time.Since(start) > 5*time.Second {
			t.Fatal("the chunk never reached the file")
		}
	}
	start := time.Now()
	resp, err := send("HEAD", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if took := time.Since(start); resp.StatusCode != http.StatusOK || resp.Header.Get("Upload-Offset") != "10" || took > 5*time.Second {
		t.Fatalf("query during a stalled chunk = %d offset %q after %v, want 200 offset 10 at once",
			resp.StatusCode, resp.Header.Get("Upload-Offset"), took)
	}
	pw.Close()
	<-patched
}

// lastLine is the last line of logs that contains substr ("" if none).
func lastLine(logs *bytes.Buffer, substr string) string {
	lines := strings.Split(logs.String(), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.Contains(lines[i], substr) {
			return lines[i]
		}
	}
	return ""
}
