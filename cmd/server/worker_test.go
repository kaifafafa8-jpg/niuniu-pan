package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"database/sql/driver"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media/mediatest"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
)

// The queue: what becomes of the videos of folders and of the films of posts once they are uploaded.

// job is one of them that waits in the queue. Both kinds go through the same steps.
type job struct {
	we                  *workerEnv
	table, id           string
	run                 func(ctx context.Context, id uint64) // starts it once
	done, failed, files int                                  // its status in the end, and how many objects it has then
	bucket              *mediatest.Bucket
	prefix              string
	name                string // of its local files
}

func (j job) start() { j.run(context.Background(), j.we.parseUint(j.id)) }

func (j job) status() int {
	j.we.t.Helper()
	return int(j.we.parseUint(j.we.text(`SELECT status FROM `+j.table+` WHERE id = ?`, j.id)))
}

func (j job) stored() map[string]string { return objects(j.bucket, j.prefix) }

// starts is the counter of the job's starts, "" when there is none.
func (j job) starts() string {
	b, _ := os.ReadFile(filepath.Join(j.we.w.Dir, "starts", j.name))
	return string(b)
}

func (j job) setStarts(n string) {
	if err := os.WriteFile(filepath.Join(j.we.w.Dir, "starts", j.name), []byte(n), 0o600); err != nil {
		j.we.t.Fatal(err)
	}
}

func (j job) original() string { return filepath.Join(j.we.w.Dir, "originals", j.name) }

// expectRetried: the job was interrupted by something that says nothing about its file. It waits for the next start, with its
// original, and this one did not count.
func (j job) expectRetried() {
	j.we.t.Helper()
	if _, err := os.Stat(j.original()); err != nil || j.status() != post.VideoProcessing || j.starts() != "0" {
		j.we.t.Fatalf("%s %s: status %d, start counter %q, original %v", j.table, j.id, j.status(), j.starts(), err)
	}
}

// expectDone: the job is, with all its objects.
func (j job) expectDone() {
	j.we.t.Helper()
	if n := len(j.stored()); j.status() != j.done || n != j.files {
		j.we.t.Fatalf("%s %s: status %d with %d objects, want %d with %d", j.table, j.id, j.status(), n, j.done, j.files)
	}
}

// mustUpload uploads a file that is taken.
func (we *workerEnv) mustUpload(token string, file []byte) {
	we.t.Helper()
	if w := we.upload(token, file); w.Code != http.StatusNoContent {
		we.t.Fatalf("upload = %d %s", w.Code, w.Body)
	}
}

// videoJob is a video of this folder that has just been uploaded.
func (we *workerEnv) videoJob(k kolAccount, id string, file []byte) job {
	we.t.Helper()
	video, up := we.kolVideo(k, id, "v", int64(len(file)))
	we.mustUpload(up["token"].(string), file)
	j := job{we: we, table: "videos", id: video, run: we.w.Process, done: post.VideoFresh, failed: post.VideoFailed, files: 7,
		bucket: we.videos, prefix: media.VideoPrefix(we.parseUint(video)), name: video}
	if j.status() != post.VideoProcessing {
		we.t.Fatalf("an uploaded video has status %d", j.status())
	}
	return j
}

// filmJob is the film of a new post, uploaded just now.
func (we *workerEnv) filmJob(k kolAccount, file []byte) (id string, j job) {
	we.t.Helper()
	p, tokens := we.kolPost(k, "f", "", media.PostVideo, 1)
	we.mustUpload(tokens[0], file)
	id, version := p["id"].(string), p["version"].(string)
	j = job{we: we, table: "versions", id: version, run: we.w.ProcessPost, done: post.Complete, failed: post.Failed, files: 2,
		bucket: we.static, prefix: media.PostPrefix(we.parseUint(id)), name: "p" + version}
	if j.status() != post.Processing {
		we.t.Fatalf("an uploaded film has status %d", j.status())
	}
	return id, j
}

// jobs are one of each kind.
func (we *workerEnv) jobs(k kolAccount, file []byte) []job {
	we.t.Helper()
	_, film := we.filmJob(k, file)
	return []job{we.videoJob(k, we.kolFolder(k, "f"), file), film}
}

// onFirstPut does something once the transcoder has stored one file. It runs on a goroutine of the uploader, where t.Fatal
// must not be called.
func onFirstPut(b *mediatest.Bucket, do func()) {
	var once sync.Once
	b.OnPut = func(string) { once.Do(do) }
}

// failPut fails the first file whose name ends like this, as a bucket does that cannot be reached.
func failPut(b *mediatest.Bucket, suffix string) {
	var failed atomic.Bool
	b.PutErr = func(key string) error {
		if strings.HasSuffix(key, suffix) && failed.CompareAndSwap(false, true) {
			return errors.New("request timed out")
		}
		return nil
	}
}

// replaceTool puts a shell script in the place of ffmpeg or the like, until the test ends.
func replaceTool(t *testing.T, name, script string) {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// makeVideo has ffmpeg write a video; the end of the name says in what format.
func makeVideo(t *testing.T, name string, args ...string) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if out, err := exec.Command("ffmpeg", append(append([]string{"-loglevel", "error"}, args...), path)...).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v %s", err, out)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// AC18: an upload becomes encrypted HLS. Once it has passed a member plays it: every segment that is stored is listed, and
// each decrypts with the key and its number as the IV.
func TestAC18_UploadedVideoBecomesPlayableEncryptedHLS(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, _ := samples(t)
	k, u := we.newKol(), we.createUser()
	we.setExpiry(u.id, we.now.Add(48*time.Hour))
	id := we.kolFolder(k, "series")
	j := we.videoJob(k, id, mp4)
	j.start()
	v := we.list(k.token, "/api/v1/kol/posts/"+id+"/videos")[0]
	if v["status"] != 5.0 || v["duration_sec"] != 14.0 || v["size_bytes"] != float64(len(mp4)) {
		t.Fatalf("the KOL sees %v", v)
	}
	j.expectDone()
	we.pass(k, id)
	we.save(u, id)
	m3u8 := expectM3u8(t, we.fetch(we.playURL(u.token, j.id)), 7)
	block, err := aes.NewCipher(we.fetch(keyURLOf(t, m3u8)).Body.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	for n, segment := range segmentsOf(m3u8) {
		object := media.SegmentObject(we.parseUint(j.id), n)
		if !strings.HasPrefix(segment, "https://"+videoHost+"/"+object+"?") {
			t.Fatalf("segment %d is at %s", n, segment)
		}
		ts, iv := we.videos.Get(object), make([]byte, 16)
		binary.BigEndian.PutUint64(iv[8:], uint64(n))
		cipher.NewCBCDecrypter(block, iv).CryptBlocks(ts, ts)
		ts = ts[:len(ts)-int(ts[len(ts)-1])] // PKCS#7
		// A wrong IV garbles only the first block, so the first packet tells: it is that of the programs or of the service.
		if pid := binary.BigEndian.Uint16(ts[1:3]) & 0x1fff; pid != 0 && pid != 0x11 || len(ts)%188 != 0 {
			t.Fatalf("segment %d: %d bytes, first packet PID %#x", n, len(ts), pid)
		}
		for i := 0; i < len(ts); i += 188 {
			if ts[i] != 0x47 {
				t.Fatalf("segment %d: packet %d has no sync byte", n, i/188)
			}
		}
	}
	we.expectLocalEmpty("tus", "originals", "work", "starts")
}

// H.264 needs even dimensions.
func TestRule_TranscodesOddSizes(t *testing.T) {
	we := newWorkerEnv(t)
	for _, j := range we.jobs(we.newKol(), makeVideo(t, "odd.mp4", "-f", "lavfi", "-i", "testsrc=size=241x323:rate=25", "-t", "3", "-pix_fmt", "yuv444p")) {
		if j.start(); j.status() != j.done {
			t.Fatalf("%s: status %d", j.table, j.status())
		}
	}
}

// Concurrency rule 1: what is deleted while the transcoder stores its output leaves nothing behind. The rows go with SQL: the
// API would delete the files too, and hide a transcoder that does not.
func TestRule_ConditionalUpdate(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, png := samples(t)
	k := we.newKol()
	deleting := func(table, id string) func() {
		return func() {
			if _, err := testDB.Exec(`DELETE FROM `+table+` WHERE id = ?`, id); err != nil {
				t.Error(err)
			}
		}
	}
	video := we.videoJob(k, we.kolFolder(k, "f"), mp4)
	onFirstPut(we.videos, deleting("videos", video.id))
	video.start()
	if n := we.rows(`SELECT id FROM videos WHERE id = ?`, video.id); n != 0 || len(video.stored()) != 0 {
		t.Fatalf("%d rows, segments %v", n, we.videos.Keys(video.prefix))
	}

	// The files of posts are never deleted on the spot: that nobody names them is for the daily sweep to see.
	_, film := we.filmJob(k, mp4)
	onFirstPut(we.static, deleting("versions", film.id))
	film.start()
	p, tokens := we.kolPost(k, "f", "", media.PostImages, 1)
	onFirstPut(we.static, deleting("versions", p["version"].(string)))
	expectTusErr(t, we.upload(tokens[0], png), http.StatusNotFound, "NOT_FOUND")
	we.expectLocalEmpty("tus", "originals", "work", "starts")
	if left := we.static.Keys("posts/"); len(left) != 4 {
		t.Fatalf("stored %v, want a film with its poster and a picture in two sizes", left)
	}
	we.now = we.now.Add(25 * time.Hour)
	we.w.Cleanup(context.Background())
	if left := we.static.Keys("posts/"); len(left) != 0 {
		t.Fatalf("after the sweep: %v", left)
	}
}

// When the last write finds that the video has changed, its segments go only if it is gone or has failed. They stay when it is
// done, and when nobody can say.
func TestRule_CommitFindsRowChanged(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, _ := samples(t)
	k := we.newKol()
	id := we.kolFolder(k, "f")
	for _, c := range []struct {
		change     string
		unreadable bool
		left       int
	}{
		{"DELETE FROM videos WHERE id = ?", false, 0},
		{"DELETE FROM videos WHERE id = ?", true, 7},
		{"UPDATE videos SET status = 4 WHERE id = ?", false, 0},
		{"UPDATE videos SET status = 5 WHERE id = ?", false, 7},
	} {
		j := we.videoJob(k, id, mp4)
		onFirstPut(we.videos, func() {
			if _, err := testDB.Exec(c.change, j.id); err != nil {
				t.Error(err)
			}
			if c.unreadable { // the next time that the status is read is after that write
				we.db.setFault(failOnce(statusRead("videos"), false))
			}
		})
		j.start()
		we.db.setFault(nil)
		if n := len(j.stored()); n != c.left {
			t.Fatalf("%s (the status unreadable: %v): %d segments left, want %d", c.change, c.unreadable, n, c.left)
		}
	}
}

// The queue is read before a job is marked as running, so one that has just ended may start again. Nothing happens to it.
func TestRule_SettledJobSurvivesRerun(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, _ := samples(t)
	for _, j := range we.jobs(we.newKol(), mp4) {
		j.start()
		j.expectDone()
		stored := j.stored()
		if j.start(); j.status() != j.done || !maps.Equal(j.stored(), stored) {
			t.Fatalf("%s: started again, status %d, the objects have changed", j.table, j.status())
		}
	}
	we.expectLocalEmpty("originals", "work", "starts")
}

// The last write goes through and its answer is lost: the job is done, and nothing of it is deleted. The next start only
// tidies up.
func TestRule_LostCommitAnswerKeepsVideo(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, _ := samples(t)
	for _, j := range we.jobs(we.newKol(), mp4) {
		we.db.setFault(failOnce(statusUpdate(j.table, j.done), true))
		j.start()
		we.db.setFault(nil)
		j.expectDone()
		stored := j.stored()
		if j.start(); j.status() != j.done || !maps.Equal(j.stored(), stored) {
			t.Fatalf("%s: started again, status %d, the objects have changed", j.table, j.status())
		}
	}
	we.expectLocalEmpty("originals", "work", "starts")
}

// That a bucket or the database cannot be reached says nothing about the file.
func TestRule_TransientFailureRetriesJob(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, _ := samples(t)
	k := we.newKol()
	for _, j := range we.jobs(k, mp4) {
		failPut(we.videos, "/3.ts")
		failPut(we.static, "-poster.bin")
		j.start()
		j.expectRetried()
		failPut(we.static, "") // the cover of the video, the film itself
		j.start()
		j.expectRetried()
		we.db.setFault(failOnce(statusUpdate(j.table, j.done), false))
		j.start()
		we.db.setFault(nil)
		j.expectRetried()
		if j.start(); j.status() != j.done {
			t.Fatalf("%s: status %d in the end", j.table, j.status())
		}
		if j.table == "videos" && we.rows(`SELECT 1 FROM videos WHERE id = ? AND cover_key IS NOT NULL`, j.id) != 1 {
			t.Fatal("a video without a cover")
		}
	}
}

func TestRule_TranscodeRestartLimits(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, _ := samples(t)
	k := we.newKol()
	for _, j := range we.jobs(k, mp4) {
		// A shutdown in the middle is no crash.
		ctx, cancel := context.WithCancel(context.Background())
		onFirstPut(j.bucket, cancel)
		j.run(ctx, we.parseUint(j.id))
		j.bucket.OnPut = nil
		j.expectRetried()
		// Twice it may begin again.
		j.setStarts("2")
		if j.start(); j.status() != j.done {
			t.Fatalf("%s: the third start ends with status %d", j.table, j.status())
		}
	}
	for _, j := range we.jobs(k, mp4) {
		j.setStarts("3")
		if j.start(); j.status() != j.failed || len(j.stored()) != 0 {
			t.Fatalf("%s: the fourth start ends with status %d", j.table, j.status())
		}
	}
	for _, j := range we.jobs(k, mp4) {
		os.Remove(j.original())
		if j.start(); j.status() != j.failed {
			t.Fatalf("%s: without its original it has status %d", j.table, j.status())
		}
	}
	we.expectLocalEmpty("originals", "work", "starts")
}

// A tool that is killed by a signal has crashed: every time counts, so a file that does it does not go round for ever.
func TestRule_ToolCrashCountsAgainstRestarts(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, _ := samples(t)
	jobs := we.jobs(we.newKol(), mp4)
	replaceTool(t, "ffmpeg", "kill -KILL $$")
	for _, j := range jobs {
		for n := 1; n <= 3; n++ {
			if j.start(); j.status() != post.VideoProcessing || j.starts() != strconv.Itoa(n) {
				t.Fatalf("%s, crash %d: status %d, start counter %q", j.table, n, j.status(), j.starts())
			}
		}
		if j.start(); j.status() != j.failed {
			t.Fatalf("%s: the fourth start ends with status %d", j.table, j.status())
		}
	}
}

// A file that ffprobe takes and the encoder does not (libx264 cannot encode this width) fails at the first start.
func TestRule_EncoderRejectionFailsJob(t *testing.T) {
	we := newWorkerEnv(t)
	for _, j := range we.jobs(we.newKol(), makeVideo(t, "wide.mkv", "-f", "lavfi", "-i", "color=size=16400x16:rate=5", "-t", "1", "-c:v", "ffv1")) {
		if j.start(); j.status() != j.failed {
			t.Fatalf("%s: status %d", j.table, j.status())
		}
	}
	we.expectLocalEmpty("originals", "work", "starts")
}

// The queue is what the database says, so a transcoder that has just been restarted goes on with it. The films of posts, which
// are small, go first.
func TestRule_QueueTakesFilmsFirst(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, _ := samples(t)
	k := we.newKol()
	id := we.kolFolder(k, "f")
	first, second := we.videoJob(k, id, mp4), we.videoJob(k, id, mp4)
	_, film := we.filmJob(k, mp4)
	// Two run at once: if it were the videos, there would be no film for as long as they are held here.
	stored := make(chan struct{})
	onFirstPut(we.static, func() { close(stored) })
	we.videos.OnPut = func(string) {
		select {
		case <-stored:
		case <-time.After(10 * time.Second):
			t.Error("the videos went first")
		}
	}
	we.runQueue(we.restart(), func() bool {
		return film.status() == film.done && first.status() == first.done && second.status() == second.done
	})
}

// A job that an outage has interrupted waits for the next poll: starting it again at once would only spin the queue.
func TestRule_QueueRetriesAtNextPoll(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, _ := samples(t)
	k := we.newKol()
	j := we.videoJob(k, we.kolFolder(k, "f"), mp4)
	var starts atomic.Int32 // each reads the status first
	var down atomic.Bool
	down.Store(true)
	read := statusRead("videos")
	we.db.setFault(func(q string, args []driver.NamedValue) (bool, error) {
		if !read(q, args) || !down.Load() {
			return true, nil
		}
		starts.Add(1)
		return false, errConnLost
	})
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { we.w.RunQueue(ctx); close(stopped) }()
	defer func() { cancel(); <-stopped }()
	time.Sleep(time.Second)
	if n := starts.Load(); n < 1 || n > 2 { // the upload has kicked the queue, which may have been just looking
		t.Fatalf("%d starts in a second", n)
	}
	down.Store(false)
	we.w.Kick()
	for deadline := time.Now().Add(time.Minute); j.status() != j.done && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	j.expectDone()
}

// A reviewer holds a verdict for 10 seconds, while the KOL cancels, uploads one more video and sends the post in again. The
// verdict is refused, and so is every other until the video is ready: the desk does not even show the post.
func TestRule_NeverJudgedWhileTranscoding(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, _ := samples(t)
	k := we.newKol()
	id := we.kolFolder(k, "f")
	we.addVideo(k, id, "ready", post.VideoFresh)
	we.send(k, id)
	held := we.item(id)["stamp"].(string)
	we.now = we.now.Add(5 * time.Second)
	we.cancel(k, id)
	j := we.videoJob(k, id, mp4)
	we.send(k, id)
	we.tryJudge(id, held, 3, nil, http.StatusConflict)

	p, err := post.One(context.Background(), testDB, we.parseUint(id), 0)
	if err != nil {
		t.Fatal(err)
	}
	stamp := hex.EncodeToString(p.Stamp(*p.SentAt))
	we.desk("GET", "/queue/"+id, nil, http.StatusNotFound)
	we.tryJudge(id, stamp, 3, nil, http.StatusConflict)
	j.start()
	if got := we.item(id)["stamp"]; got != stamp {
		t.Fatalf("the stamp is %v, was %s", got, stamp)
	}
	we.tryJudge(id, held, 3, nil, http.StatusConflict)
	we.tryJudge(id, stamp, 3, nil, http.StatusNoContent)
}

// The transcoder's account can do all that the transcoder does, and hardly anything else: whoever breaks into it reads no
// grades, no passwords and no reasons.
func TestRule_TranscoderGrants(t *testing.T) {
	we := newWorkerEnv(t)
	for _, q := range []string{
		"SELECT kol_id FROM posts", "UPDATE posts SET online = 1", "DELETE FROM posts WHERE id = 0", "SELECT password_hash FROM kols", "SELECT totp_secret FROM kols", "SELECT token_hash FROM kols", "UPDATE kols SET name = 'x'",
		"SELECT id FROM staff", "SELECT id FROM verdicts", "SELECT id FROM logs", "SELECT id FROM users",
		"DELETE FROM versions WHERE id = 0", "DELETE FROM videos WHERE id = 0", "INSERT INTO versions (id) VALUES (1)", "INSERT INTO videos (id) VALUES (1)",
		"SELECT id FROM orders", "SELECT id FROM purchases",
	} {
		_, err := we.db.Exec(q)
		var refused *mysql.MySQLError
		if !errors.As(err, &refused) || refused.Number != 1142 && refused.Number != 1143 { // no right to the table, to the column
			t.Errorf("%s: %v", q, err)
		}
	}

	logs := captureLog(t)
	mp4, png := samples(t)
	k := we.newKol()
	jobs := we.jobs(k, mp4)
	we.kolVideo(k, we.kolFolder(k, "f"), "never uploaded", 1)
	p, tokens := we.kolPost(k, "f", "", media.PostImages, 1)
	we.mustUpload(tokens[0], png)
	album := we.paidPost(k, "picture", "f")
	picture, up := we.kolVideo(k, album, "p", int64(len(png)))
	we.mustUpload(up["token"].(string), png)
	for range 2 { // the second takes the place of the first
		we.mustUpload(we.frontToken(k, album), png)
		we.mustUpload(we.avatarToken(k), png)
		we.mustUpload(we.coverToken(k, jobs[0].id), png)
	}
	we.runQueue(we.w, func() bool { return jobs[0].status() == jobs[0].done && jobs[1].status() == jobs[1].done })
	we.now = we.now.Add(25 * time.Hour)
	we.w.ExpireUploads(context.Background())
	we.w.Cleanup(context.Background())
	if we.text(`SELECT status FROM versions WHERE id = ?`, p["version"]) != "4" || we.videoStatus(picture) != post.VideoFresh || strings.Contains(logs.String(), "level=ERROR") {
		t.Fatalf("logged %s", logs)
	}
}
