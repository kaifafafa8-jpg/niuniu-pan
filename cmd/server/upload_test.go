package main

import (
	"database/sql/driver"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/sign"
)

// The tus entry: who may upload what, and what becomes of an upload when something goes wrong.

// begin starts an upload of so many bytes, which must be allowed, and returns its address.
func (we *workerEnv) begin(token string, length int) string {
	we.t.Helper()
	w := we.create(token, length)
	if w.Code != http.StatusCreated {
		we.t.Fatalf("tus create = %d %s", w.Code, w.Body)
	}
	return w.Header().Get("Location")
}

// pictures are a post with so many pictures to come: its id, its version and their upload tokens.
func (we *workerEnv) pictures(k kolAccount, count int) (id, version string, tokens []string) {
	we.t.Helper()
	p, tokens := we.kolPost(k, "f", "", media.PostImages, count)
	return p["id"].(string), p["version"].(string), tokens
}

func (we *workerEnv) versionStatus(version string) int {
	we.t.Helper()
	return int(we.parseUint(we.text(`SELECT status FROM versions WHERE id = ?`, version)))
}

// AC21: a token is good for one file of one version, up to the limit of its kind. The transcoder holds KOLs to it.
func TestAC21_UploadTokensCarryPerFileLimits(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	key := sign.Key(testSignMaster, "upload")
	for mediaType, limit := range map[int]int64{media.PostImages: 20 << 20, media.PostVideo: 50 << 20} {
		count := map[int]int{media.PostImages: 9, media.PostVideo: 1}[mediaType]
		p, tokens := we.kolPost(k, "f", "", mediaType, count)
		if len(tokens) != count {
			t.Fatalf("%d tokens for %d files", len(tokens), count)
		}
		for slot, token := range tokens {
			want := sign.UploadClaims{Kind: sign.KindVersion, TargetID: p["version"].(string), Slot: slot, MaxBytes: limit, Exp: we.now.Unix() + 86400}
			if c, err := sign.ParseUploadToken(key, token, we.now); err != nil || c != want {
				t.Fatalf("token %d = %+v %v, want %+v", slot, c, err, want)
			}
		}
		we.begin(tokens[0], int(limit))
		expectTusErr(t, we.create(tokens[0], int(limit)+1), http.StatusRequestEntityTooLarge, "MEDIA_INVALID")
		beyond := sign.UploadClaims{Kind: sign.KindVersion, TargetID: p["version"].(string), Slot: count, MaxBytes: 100, Exp: we.now.Unix() + 60}
		expectTusErr(t, we.create(sign.UploadToken(key, beyond), 10), http.StatusNotFound, "NOT_FOUND")
	}
	expectTusErr(t, we.create(we.avatarToken(k), 2<<20+1), http.StatusRequestEntityTooLarge, "MEDIA_INVALID")
	video, up := we.kolVideo(k, we.kolFolder(k, "f"), "v", 1000)
	expectTusErr(t, we.create(up["token"].(string), 1001), http.StatusRequestEntityTooLarge, "MEDIA_INVALID")
	expectTusErr(t, we.create(we.coverToken(k, video), 20<<20+1), http.StatusRequestEntityTooLarge, "MEDIA_INVALID")
}

func TestRule_UploadToken(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, png := samples(t)
	k := we.newKol()
	id := we.kolFolder(k, "f")
	video, up := we.kolVideo(k, id, "v", int64(len(mp4)))
	token := up["token"].(string)

	payload, sig, _ := strings.Cut(token, ".")
	claims, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		t.Fatal(err)
	}
	raised := strings.Replace(string(claims), fmt.Sprint(len(mp4)), fmt.Sprint(len(mp4)*10), 1)
	expectTusErr(t, we.create(base64.RawURLEncoding.EncodeToString([]byte(raised))+"."+sig, len(mp4)*2), http.StatusForbidden, "SIGNATURE_INVALID")
	expectTusErr(t, we.create("", 1), http.StatusForbidden, "SIGNATURE_INVALID")
	metadata := "token " + base64.StdEncoding.EncodeToString([]byte(token))
	expectTusErr(t, we.tus("POST", "/files/", map[string]string{"Upload-Defer-Length": "1", "Upload-Metadata": metadata}, nil),
		http.StatusBadRequest, "INVALID_ARGUMENT")
	// Bytes come by PATCH alone, where they are checked.
	expectTusErr(t, we.tus("POST", "/files/", map[string]string{"Upload-Length": strconv.Itoa(len(mp4)), "Upload-Metadata": metadata,
		"Content-Type": "application/offset+octet-stream"}, mp4), http.StatusBadRequest, "INVALID_ARGUMENT")

	// Once it has expired, an upload that has begun cannot go on, nor be asked for, by whatever way.
	loc := we.begin(token, len(mp4))
	if w := we.patch(loc, 0, mp4[:100]); w.Code != http.StatusNoContent {
		t.Fatalf("patch = %d %s", w.Code, w.Body)
	}
	we.now = we.now.Add(24 * time.Hour)
	expectTusErr(t, we.create(token, len(mp4)), http.StatusForbidden, "SIGNATURE_INVALID")
	for _, method := range []string{"PATCH", "HEAD"} {
		header := map[string]string{"Upload-Offset": "100", "Content-Type": "application/offset+octet-stream"}
		for _, path := range []string{mustPath(t, loc), mustPath(t, loc) + "/"} {
			if w := we.tus(method, path, header, mp4[100:200]); w.Code != http.StatusForbidden {
				t.Fatalf("%s %s after it expired = %d", method, path, w.Code)
			}
		}
		header["X-HTTP-Method-Override"] = method
		if w := we.tus("POST", mustPath(t, loc), header, mp4[100:200]); w.Code < 400 {
			t.Fatalf("POST for %s after it expired = %d", method, w.Code)
		}
	}
	we.now = we.now.Add(-24 * time.Hour)

	// What a token is for must still be waiting for it.
	we.mustUpload(token, mp4)
	expectTusErr(t, we.create(token, len(mp4)), http.StatusConflict, "INVALID_STATE")
	cover := we.coverToken(k, video)
	we.becomes(video, post.VideoRefused)
	expectTusErr(t, we.create(cover, 10), http.StatusConflict, "INVALID_STATE")
	we.kolDo(k, "DELETE", "/videos/"+video, nil, http.StatusNoContent)
	expectTusErr(t, we.create(token, len(mp4)), http.StatusNotFound, "NOT_FOUND")
	expectTusErr(t, we.create(cover, 10), http.StatusNotFound, "NOT_FOUND")

	front := we.frontToken(k, id)
	we.kolDo(k, "DELETE", "/posts/"+id, nil, http.StatusNoContent)
	expectTusErr(t, we.create(front, 10), http.StatusNotFound, "NOT_FOUND")
	album := we.paidPost(k, "picture", "f")
	picture, up := we.kolVideo(k, album, "p", int64(len(png)))
	token = up["token"].(string)
	expectTusErr(t, we.create(token, len(png)+1), http.StatusRequestEntityTooLarge, "MEDIA_INVALID")
	we.mustUpload(token, png)
	expectTusErr(t, we.create(token, len(png)), http.StatusConflict, "INVALID_STATE")
	we.kolDo(k, "DELETE", "/videos/"+picture, nil, http.StatusNoContent)
	expectTusErr(t, we.create(token, len(png)), http.StatusNotFound, "NOT_FOUND")

	id, _, tokens := we.pictures(k, 2)
	we.mustUpload(tokens[0], png)
	expectTusErr(t, we.create(tokens[0], len(png)), http.StatusConflict, "INVALID_STATE")
	we.edit(k, id, "", media.PostImages, keep(2, 0))
	expectTusErr(t, we.create(tokens[1], len(png)), http.StatusNotFound, "NOT_FOUND")
}

// The pages that upload are the KOL's and the admin's, who sets avatars. A page of another origin may not even ask.
func TestRule_UploadOrigins(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	_, _, tokens := we.pictures(we.newKol(), 1)
	path := mustPath(t, we.begin(tokens[0], len(png)))
	for origin, allowed := range map[string]bool{
		"https://" + kolHost: true, "https://" + adminHost: true, "https://" + reviewHost: false, "https://" + driveHost: false,
		"https://evil.test": false, "http://" + kolHost: false,
	} {
		want, status := "", http.StatusForbidden
		if allowed {
			want, status = origin, http.StatusOK
		}
		w := we.tus("OPTIONS", "/files/", map[string]string{"Origin": origin, "Access-Control-Request-Method": "POST"}, nil)
		if w.Code != status || w.Header().Get("Access-Control-Allow-Origin") != want {
			t.Fatalf("preflight from %s = %d %v", origin, w.Code, w.Header())
		}
		w = we.tus("HEAD", path, map[string]string{"Origin": origin}, nil)
		if w.Header().Get("Access-Control-Allow-Origin") != want {
			t.Fatalf("query from %s = %d %v", origin, w.Code, w.Header())
		}
		if exposed := w.Header().Get("Access-Control-Expose-Headers"); allowed && exposed != "Location, Upload-Offset, Upload-Length, Tus-Resumable" {
			t.Fatalf("headers that a page may read: %q", exposed)
		}
	}
}

// There is one upload for each place: a new one takes the place of what has been begun, which is not found any more.
func TestRule_NewUploadReplacesOld(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	_, version, tokens := we.pictures(we.newKol(), 1)
	old := we.begin(tokens[0], len(png))
	if w := we.patch(old, 0, png[:10]); w.Code != http.StatusNoContent {
		t.Fatalf("patch = %d %s", w.Code, w.Body)
	}
	loc := we.begin(tokens[0], len(png))
	if w := we.tus("HEAD", mustPath(t, old), nil, nil); w.Code != http.StatusNotFound {
		t.Fatalf("query for the old one = %d", w.Code)
	}
	expectTusErr(t, we.patch(old, 10, png[10:]), http.StatusNotFound, "NOT_FOUND")
	if w := we.patch(loc, 0, png); w.Code != http.StatusNoContent || we.versionStatus(version) != post.Complete {
		t.Fatalf("the new one = %d %s, the version has status %d", w.Code, w.Body, we.versionStatus(version))
	}
	we.expectLocalEmpty("tus")
}

// A chunk that meets its replacement comes before it (204) or too late (404), and never gets tusd's own 500, which names the
// transcoder's files. The wait looks for the moment between the two.
func TestRule_ReplacedUploadRaceIsNotFound(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	_, _, tokens := we.pictures(we.newKol(), 1)
	var wait time.Duration
	for range 500 {
		old := we.begin(tokens[0], len(png))
		var wg sync.WaitGroup
		wg.Go(func() { we.create(tokens[0], len(png)) })
		time.Sleep(wait)
		w := we.patch(old, 0, png[:10])
		wg.Wait()
		if w.Code == http.StatusNoContent {
			wait += 10 * time.Microsecond
		} else {
			expectTusErr(t, w, http.StatusNotFound, "NOT_FOUND")
			wait -= 10 * time.Microsecond
		}
	}
}

// A chunk that is stuck lets go of its upload as soon as the page asks how far it is: tusd interrupts it through the
// connection's read deadline, which every ResponseWriter around it must hand on. Otherwise the query fails after 20s.
func TestRule_StalledChunkYieldsToQuery(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	_, _, tokens := we.pictures(we.newKol(), 1)
	srv := httptest.NewServer(we.h)
	defer srv.Close()
	path := mustPath(t, we.begin(tokens[0], len(png)))
	send := func(method string, body io.Reader, header map[string]string) (*http.Response, error) {
		r, err := http.NewRequest(method, srv.URL+path, body)
		if err != nil {
			return nil, err
		}
		r.Header.Set("Tus-Resumable", "1.0.0")
		for k, v := range header {
			r.Header.Set(k, v)
		}
		if body != nil {
			r.ContentLength = int64(len(png))
		}
		resp, err := srv.Client().Do(r)
		if err == nil {
			resp.Body.Close()
		}
		return resp, err
	}
	pr, pw := io.Pipe()
	defer pw.Close()
	patched := make(chan struct{})
	go func() {
		send("PATCH", pr, map[string]string{"Upload-Offset": "0", "Content-Type": "application/offset+octet-stream"})
		close(patched)
	}()
	if _, err := pw.Write(png[:10]); err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(we.w.Dir, "tus", filepath.Base(path))
	for start := time.Now(); ; time.Sleep(5 * time.Millisecond) {
		if fi, err := os.Stat(data); err == nil && fi.Size() == 10 {
			break // tusd is in the middle of the chunk, and holds the upload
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
	if took := time.Since(start); resp.StatusCode != http.StatusOK || resp.Header.Get("Upload-Offset") != "10" || took > 5*time.Second {
		t.Fatalf("query = %d, offset %q, after %v", resp.StatusCode, resp.Header.Get("Upload-Offset"), took)
	}
	pw.Close()
	<-patched
}

// When tusd cannot write its files, as on a broken disk, the page is told INTERNAL. The error itself names files of the
// transcoder and goes to the log.
func TestRule_TusFileErrorIsInternal(t *testing.T) {
	we := newWorkerEnv(t)
	_, _, tokens := we.pictures(we.newKol(), 1)
	logs := captureLog(t)
	expectHidden := func(w *httptest.ResponseRecorder) {
		t.Helper()
		expectTusErr(t, w, http.StatusInternalServerError, "INTERNAL")
		if strings.Contains(w.Body.String(), we.w.Dir) || !strings.Contains(logs.String(), "level=ERROR msg=tus ") || !strings.Contains(logs.String(), we.w.Dir) {
			t.Fatalf("answered %s, logged %s", w.Body, logs)
		}
		logs.Reset()
	}
	loc := we.begin(tokens[0], 1<<20)
	data := filepath.Join(we.w.Dir, "tus", filepath.Base(loc))
	os.Remove(data)
	if err := os.Mkdir(data, 0o700); err != nil { // it is there, but nobody can write to it
		t.Fatal(err)
	}
	fi, err := os.Stat(data)
	if err != nil {
		t.Fatal(err)
	}
	expectHidden(we.patch(loc, int(fi.Size()), []byte("0123456789")))

	dir := filepath.Join(we.w.Dir, "tus")
	os.RemoveAll(dir)
	if err := os.WriteFile(dir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	expectHidden(we.create(tokens[0], 10))
}

// What is no video, or no picture, fails what it was uploaded for, at once.
func TestRule_UploadRejectsBadMedia(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, png := samples(t)
	k := we.newKol()
	id := we.kolFolder(k, "f")
	for _, file := range [][]byte{png, []byte(strings.Repeat("not a video ", 100))} {
		video, up := we.kolVideo(k, id, "v", int64(len(file)))
		expectTusErr(t, we.upload(up["token"].(string), file), http.StatusUnsupportedMediaType, "MEDIA_INVALID")
		film, tokens := we.kolPost(k, "f", "", media.PostVideo, 1)
		expectTusErr(t, we.upload(tokens[0], file), http.StatusUnsupportedMediaType, "MEDIA_INVALID")
		if v, f := we.videoStatus(video), we.versionStatus(film["version"].(string)); v != post.VideoFailed || f != post.Failed {
			t.Fatalf("the video has status %d, the film %d", v, f)
		}
	}
	_, version, tokens := we.pictures(k, 1)
	expectTusErr(t, we.upload(tokens[0], mp4), http.StatusUnsupportedMediaType, "MEDIA_INVALID")
	if st := we.versionStatus(version); st != post.Failed {
		t.Fatalf("the pictures have status %d", st)
	}
	we.expectLocalEmpty("tus", "originals")
}

// A file that crashes ffprobe is thrown away: kept, it would crash it at every poll for a day.
func TestRule_ProbeCrashEndsUpload(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, _ := samples(t)
	k := we.newKol()
	video, up := we.kolVideo(k, we.kolFolder(k, "f"), "v", int64(len(mp4)))
	runs := filepath.Join(t.TempDir(), "runs")
	replaceTool(t, "ffprobe", "echo >> "+runs+"\nkill -KILL $$")
	expectTusErr(t, we.upload(up["token"].(string), mp4), http.StatusInternalServerError, "INTERNAL")
	if b, _ := os.ReadFile(runs); len(b) != 1 || we.videoStatus(video) != post.VideoUploading {
		t.Fatalf("ffprobe ran %d times, the video has status %d", len(b), we.videoStatus(video))
	}
	we.expectLocalEmpty("tus", "originals")
}

// The database fails while an upload ends. The file is not lost: the page is told to try again, finds that all of it has
// arrived, and the transcoder goes on with it by itself, also after a restart.
func TestRule_UploadFinishSurvivesDatabaseFailure(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, _ := samples(t)
	k := we.newKol()
	id := we.kolFolder(k, "f")
	queued := statusUpdate("videos", post.VideoProcessing)

	// It is queued and the answer is lost, but reading the row again shows it.
	we.db.setFault(failOnce(queued, true))
	we.videoJob(k, id, mp4)
	we.expectLocalEmpty("tus")

	// An earlier try, whose answer was lost, goes through just before this one: the row is queued already.
	video, up := we.kolVideo(k, id, "v", int64(len(mp4)))
	we.db.setFault(func(q string, args []driver.NamedValue) (bool, error) {
		if queued(q, args) {
			we.exec(`UPDATE videos SET status = 2 WHERE id = ?`, video)
		}
		return true, nil
	})
	we.mustUpload(up["token"].(string), mp4)
	we.db.setFault(nil)

	// It is queued, and nobody can say so: the upload stays, and the queue finds the original.
	unsure, up := we.kolVideo(k, id, "v", int64(len(mp4)))
	we.db.setFault(faults(failOnce(queued, true), failOnce(statusRead("videos"), false)))
	expectTusErr(t, we.upload(up["token"].(string), mp4), http.StatusInternalServerError, "INTERNAL")
	we.db.setFault(nil)
	we.runQueue(we.w, func() bool {
		left, _ := os.ReadDir(filepath.Join(we.w.Dir, "tus"))
		return we.videoStatus(video) == post.VideoFresh && we.videoStatus(unsure) == post.VideoFresh && len(left) == 0
	})

	// It never reaches the database.
	video, up = we.kolVideo(k, id, "v", int64(len(mp4)))
	loc := we.begin(up["token"].(string), len(mp4))
	we.db.setFault(failOnce(queued, false))
	expectTusErr(t, we.patch(loc, 0, mp4), http.StatusInternalServerError, "INTERNAL")
	we.db.setFault(nil)
	if w := we.tus("HEAD", mustPath(t, loc), nil, nil); w.Header().Get("Upload-Offset") != strconv.Itoa(len(mp4)) || we.videoStatus(video) != post.VideoUploading {
		t.Fatalf("query = %d, offset %q, the video has status %d", w.Code, w.Header().Get("Upload-Offset"), we.videoStatus(video))
	}
	we.runQueue(we.restart(), func() bool { return we.videoStatus(video) == post.VideoFresh })
	we.expectLocalEmpty("tus", "originals", "work", "starts")
}

// A picture that could not be stored is finished later as well: the page thinks that it is done.
func TestRule_ImageFinishRetriedAfterStorageFailure(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	_, version, tokens := we.pictures(we.newKol(), 1)
	failPut(we.static, "-small.bin")
	expectTusErr(t, we.upload(tokens[0], png), http.StatusInternalServerError, "INTERNAL")
	if st := we.versionStatus(version); st != post.Uploading {
		t.Fatalf("status %d", st)
	}
	we.runQueue(we.w, func() bool { return we.versionStatus(version) == post.Complete })
	we.expectLocalEmpty("tus")
}

// An upload that waits like that and whose file is gone, by the daily cleanup or a crash, is forgotten. It is no verdict: the
// KOL can upload the picture again.
func TestRule_PendingUploadWithoutFileIsDropped(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	_, version, tokens := we.pictures(we.newKol(), 1)
	failPut(we.static, "-large.bin")
	expectTusErr(t, we.upload(tokens[0], png), http.StatusInternalServerError, "INTERNAL")
	infos, _ := filepath.Glob(filepath.Join(we.w.Dir, "tus", "*.info"))
	if len(infos) != 1 {
		t.Fatalf("%d uploads on the disk", len(infos))
	}
	if err := os.Remove(strings.TrimSuffix(infos[0], ".info")); err != nil {
		t.Fatal(err)
	}
	we.runQueue(we.w, func() bool { left, _ := os.ReadDir(filepath.Join(we.w.Dir, "tus")); return len(left) == 0 })
	if st := we.versionStatus(version); st != post.Uploading {
		t.Fatalf("status %d", st)
	}
	we.mustUpload(tokens[0], png)
	if st := we.versionStatus(version); st != post.Complete {
		t.Fatalf("uploaded again: status %d", st)
	}
}
