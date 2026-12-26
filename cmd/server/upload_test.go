package main

import (
	"bytes"
	"context"
	"database/sql/driver"
	"encoding/base64"
	"encoding/binary"
	"fmt"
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

// A post is published once every image is stored and its size written ("图片帖什么时候算传齐"). The post's row
// lock keeps images that finish together from overwriting each other's size.
func TestRule_PublishedPostHasAllSizes(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	k := we.newKol()
	post, tokens := we.kolPost(k, we.kolFolder(k, "f"), "", 1, 3)
	id := post["id"].(string)
	if got := sizesOf(post); got != "- - -" {
		t.Fatalf("new post has sizes %s", got)
	}
	loc := we.create(tokens[1], len(png)).Header().Get("Location")
	// Image 0 finishing: its size is written but not committed yet.
	tx, err := testDB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE posts SET media_sizes = JSON_SET(media_sizes, '$[0]', JSON_OBJECT('width', 5, 'height', 6)) WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	stored := make(chan struct{})
	var once sync.Once
	we.static.OnPut = func(string) { once.Do(func() { close(stored) }) }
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
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if code := <-done; code != http.StatusNoContent || we.postStatus(id) != 1 || we.mediaSizes(id) != "5x6 64x48 -" {
		t.Fatalf("image 1 = %d, post status %d, sizes %s", code, we.postStatus(id), we.mediaSizes(id))
	}

	// Image 2 is stored, but writing its size fails: the post waits for the next poll.
	we.db.setFault(failOnce(func(q string, _ []driver.NamedValue) bool {
		return strings.HasPrefix(q, "UPDATE posts SET media_sizes = ?")
	}, false))
	expectTusErr(t, we.upload(tokens[2], png), http.StatusInternalServerError, "INTERNAL")
	we.db.setFault(nil)
	if n := len(we.static.Keys(we.postPrefix(id) + "img/2")); n != 2 || we.postStatus(id) != 1 {
		t.Fatalf("%d objects of image 2, post status %d; want 2 and 1", n, we.postStatus(id))
	}
	we.runQueue(we.w, func() bool { return we.postStatus(id) == 5 })
	if got := we.mediaSizes(id); got != "5x6 64x48 64x48" {
		t.Fatalf("published with sizes %s", got)
	}

	// The same for a video.
	mp4, _ := samples(t)
	post, tokens = we.kolPost(k, we.kolFolder(k, "v"), "", 2, 1)
	id = post["id"].(string)
	we.upload(tokens[0], mp4)
	we.db.setFault(failOnce(func(q string, _ []driver.NamedValue) bool {
		return strings.HasPrefix(q, "UPDATE posts SET media_sizes = ?")
	}, false))
	we.w.ProcessPost(context.Background(), we.parseUint(id))
	we.db.setFault(nil)
	if n := len(we.static.Keys(we.postPrefix(id))); n != 2 || we.postStatus(id) != 2 {
		t.Fatalf("%d objects of the video, post status %d; want 2 and 2", n, we.postStatus(id))
	}
	we.w.ProcessPost(context.Background(), we.parseUint(id))
	if got := we.mediaSizes(id); we.postStatus(id) != 5 || got == "-" {
		t.Fatalf("processed again: status %d, sizes %s", we.postStatus(id), got)
	}
}

// media_sizes and the poster of what KOLs really upload: a phone's sideways photo and video, a picture and a
// video over the limit, and a video whose pixels are not square.
func TestRule_MediaSizesMatchFiles(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	feedPost := func() map[string]any {
		st, out := we.do(call{host: findHost, method: "GET", path: "/api/v1/feed?limit=1&kol_id=" + k.id})
		if st != http.StatusOK {
			t.Fatalf("feed = %d %v", st, out)
		}
		return out["items"].([]any)[0].(map[string]any)
	}

	sideways := withExif(t, makeImage(t, "s.jpg", 400, 300), exifOrientation, 6)
	_, tokens := we.kolPost(k, we.kolFolder(k, "images"), "", 1, 2)
	for i, img := range [][]byte{sideways, makeImage(t, "wide.png", 4096, 1000)} {
		if w := we.upload(tokens[i], img); w.Code != http.StatusNoContent {
			t.Fatalf("image %d = %d %s", i, w.Code, w.Body)
		}
	}
	p := feedPost()
	if got := sizesOf(p); got != "300x400 2048x500" || p["video_poster_url"] != nil {
		t.Fatalf("images: sizes %s, poster %v", got, p["video_poster_url"])
	}
	for i, url := range p["image_urls"].([]any) {
		if w, h := imageSize(t, we.picture(url)); strings.Fields(sizesOf(p))[i] != fmt.Sprintf("%dx%d", w, h) {
			t.Fatalf("image %d is %dx%d", i, w, h)
		}
	}

	for _, c := range []struct{ name, size, filter, rotation, want string }{
		{"upright", "320x180", "null", "0", "320x180"},
		{"sideways", "320x180", "null", "90", "180x320"},
		{"pixels twice as wide as high", "160x180", "setsar=2", "0", "320x180"},
		{"those sideways", "160x180", "setsar=2", "90", "90x160"},
		{"over the limit", "3000x200", "null", "0", "2048x137"},
	} {
		we.now = we.now.Add(time.Second)
		post, tokens := we.kolPost(k, we.kolFolder(k, c.name), "", 2, 1)
		if w := we.upload(tokens[0], makeVideo(t, c.size, c.filter, c.rotation)); w.Code != http.StatusNoContent {
			t.Fatalf("%s = %d %s", c.name, w.Code, w.Body)
		}
		we.w.ProcessPost(context.Background(), we.parseUint(post["id"].(string)))
		p := feedPost()
		if p["id"] != post["id"] || sizesOf(p) != c.want {
			t.Fatalf("%s: post %v has sizes %s, want %s", c.name, p["id"], sizesOf(p), c.want)
		}
		poster := we.picture(p["video_poster_url"])
		if w, h := imageSize(t, poster); fmt.Sprintf("%dx%d", w, h) != c.want || !bytes.HasPrefix(poster, []byte("RIFF")) {
			t.Fatalf("%s: the poster is %dx%d", c.name, w, h)
		}
		var w, h float64
		fmt.Sscanf(c.want, "%fx%f", &w, &h)
		if got := displayRatio(t, we.static.Get(objectOf(p["video_url"]))); got < w/h*0.98 || got > w/h*1.02 {
			t.Fatalf("%s: the video is shown at %.3f, its poster at %.3f", c.name, got, w/h)
		}
	}
}

// The poster is what the feed shows until the video plays: the change to its first frame must not be seen. HD
// video has other colour numbers than a webp.
func TestRule_PosterHasColoursOfVideo(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	post, tokens := we.kolPost(k, we.kolFolder(k, "f"), "", 2, 1)
	// Green in the first frame only: the poster must be that one.
	green := makeVideo(t, "1280x720", "drawbox=c=0xc00000:t=fill,drawbox=c=0x00c000:t=fill:enable='eq(n,0)',scale=out_color_matrix=bt709,format=yuv420p,setparams=colorspace=bt709", "0")
	if w := we.upload(tokens[0], green); w.Code != http.StatusNoContent {
		t.Fatalf("upload = %d %s", w.Code, w.Body)
	}
	we.w.ProcessPost(context.Background(), we.parseUint(post["id"].(string)))
	colour := func(file []byte) []byte {
		cmd := exec.Command("ffmpeg", "-loglevel", "error", "-i", filepath.Join(t.TempDir(), "file"), "-frames:v", "1", "-vf", "scale=64:64,format=rgb24", "-f", "rawvideo", "-")
		if err := os.WriteFile(cmd.Args[4], file, 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := cmd.Output()
		if err != nil || len(out) != 3*64*64 {
			t.Fatalf("ffmpeg: %v, %d bytes", err, len(out))
		}
		return out[:3]
	}
	p := we.kolPostByFolder(k, post["folder"].(map[string]any)["id"].(string))
	video, poster := colour(we.static.Get(objectOf(p["video_url"]))), colour(we.picture(p["video_poster_url"]))
	for i := range video {
		if d := int(video[i]) - int(poster[i]); d < -6 || d > 6 {
			t.Fatalf("the video is %v, its poster %v", video, poster)
		}
	}
}

// makeVideo writes a one-second video; rotation is what a phone held upright writes beside the frames.
func makeVideo(t *testing.T, size, filter, rotation string) []byte {
	t.Helper()
	dir := t.TempDir()
	frames, out := filepath.Join(dir, "f.mp4"), filepath.Join(dir, "v.mp4")
	for _, args := range [][]string{
		{"-f", "lavfi", "-i", "testsrc=duration=1:rate=5:size=" + size, "-vf", filter, "-pix_fmt", "yuv420p", frames},
		{"-display_rotation", rotation, "-i", frames, "-c", "copy", out},
	} {
		if b, err := exec.Command("ffmpeg", append([]string{"-loglevel", "error"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("ffmpeg: %v %s", err, b)
		}
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// displayRatio is width / height as a player shows the video.
func displayRatio(t *testing.T, mp4 []byte) float64 {
	t.Helper()
	path := filepath.Join(t.TempDir(), "v.mp4")
	if err := os.WriteFile(path, mp4, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "v", "-show_entries", "stream=display_aspect_ratio", "-of", "csv=p=0", path).Output()
	var w, h float64
	if n, _ := fmt.Sscanf(string(out), "%f:%f", &w, &h); err != nil || n != 2 {
		t.Fatalf("ffprobe: %v %q", err, out)
	}
	return w / h
}

// v1.2-7, v1.11: post images are shrunk to a longest side of 2048, their small copies to a height of 720 (a
// panorama's to a width of 2048), and avatars to 512, never enlarged, and every image loses its metadata (EXIF may carry the shooter's GPS position).
func TestRule_ImagesResizedAndStripped(t *testing.T) {
	we := newWorkerEnv(t)
	_, small := samples(t) // 64x48
	wide := makeImage(t, "wide.png", 3000, 1000)
	exif := withExif(t, makeImage(t, "exif.jpg", 40, 30), exifDescription, "GPS-SECRET")
	k := we.newKol()
	f := we.kolFolder(k, "f")
	sideways := withExif(t, makeImage(t, "sideways.jpg", 3000, 1500), exifOrientation, 6)
	_, tokens := we.kolPost(k, f, "", 1, 4)
	for i, img := range [][]byte{wide, exif, small, sideways} {
		if w := we.upload(tokens[i], img); w.Code != http.StatusNoContent {
			t.Fatalf("image %d = %d %s", i, w.Code, w.Body)
		}
	}
	p := we.kolPostByFolder(k, f)
	for i, want := range []struct{ source, large, small string }{
		{"3000x1000", "2048x683", "2048x683"},
		{"40x30", "40x30", "40x30"},
		{"64x48", "64x48", "64x48"},
		{"3000x1500 on its side", "1024x2048", "360x720"},
	} {
		for field, size := range map[string]string{"image_urls": want.large, "image_small_urls": want.small} {
			img := we.picture(p[field].([]any)[i])
			if w, h := imageSize(t, img); fmt.Sprintf("%dx%d", w, h) != size {
				t.Fatalf("%s stored in %s as %dx%d, want %s", want.source, field, w, h, size)
			}
			if bytes.Contains(img, []byte("GPS-SECRET")) {
				t.Fatalf("%s: the stored image keeps the source's EXIF", field)
			}
		}
	}

	avatar := we.kolDo(k, "POST", "/me/avatar-upload", nil, http.StatusOK)["upload"].(map[string]any)["token"].(string)
	if w := we.upload(avatar, withExif(t, makeImage(t, "avatar.jpg", 1000, 600), exifDescription, "GPS-SECRET")); w.Code != http.StatusNoContent {
		t.Fatalf("avatar = %d %s", w.Code, w.Body)
	}
	url := we.kolDo(k, "GET", "/me", nil, http.StatusOK)["avatar_url"].(string)
	img := we.picture(url)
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

const (
	exifDescription = 0x010E
	exifOrientation = 0x0112
)

// withExif puts an EXIF segment with one entry right after the jpeg's SOI: a text, or a small number.
func withExif(t *testing.T, jpg []byte, tag uint16, value any) []byte {
	t.Helper()
	if !bytes.HasPrefix(jpg, []byte{0xFF, 0xD8}) {
		t.Fatal("not a jpeg")
	}
	be := binary.BigEndian
	tiff := []byte("MM\x00\x2A")
	tiff = be.AppendUint32(tiff, 8) // IFD0 offset
	tiff = be.AppendUint16(tiff, 1) // one entry
	tiff = be.AppendUint16(tiff, tag)
	switch v := value.(type) {
	case string:
		tiff = be.AppendUint16(tiff, 2) // ASCII
		tiff = be.AppendUint32(tiff, uint32(len(v)+1))
		tiff = be.AppendUint32(tiff, 26) // value offset: 8 + 2 + 12 + 4
		tiff = be.AppendUint32(tiff, 0)  // no next IFD
		tiff = append(append(tiff, v...), 0)
	case int:
		tiff = be.AppendUint16(tiff, 3) // SHORT, held in the entry itself
		tiff = be.AppendUint32(tiff, 1)
		tiff = be.AppendUint32(tiff, uint32(v)<<16)
		tiff = be.AppendUint32(tiff, 0)
	}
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
		r.Host = "upload." + backendHost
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
