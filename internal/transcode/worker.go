// Package transcode is the transcoder process: the tus upload entry, the video queue (folder videos:
// ffmpeg to AES-128 HLS in the video bucket; films of posts: ffmpeg to a plain faststart mp4), pictures
// (avatars, covers and post images: vips to webp, stored encrypted) and the daily cleanup.
package transcode

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	tusd "github.com/tus/tusd/v2/pkg/handler"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/sign"
)

// maxJobs is how many ffmpeg runs at once; maxStarts is the first run plus the two re-runs the contract
// allows after crashes, so a file that crashes the transcoder cannot cause endless restarts.
const (
	maxJobs     = 2
	maxStarts   = 3
	pollEvery   = 30 * time.Second
	uploadConns = 8
)

type Worker struct {
	DB *sql.DB
	// Videos holds the HLS of the folders; Static holds all pictures, and the films of posts.
	Videos, Static media.Bucket
	// ContentKey seals each video's HLS key into videos.enc_key and derives the keys of the pictures;
	// UploadKey verifies upload tokens.
	ContentKey, UploadKey []byte
	// Dir is the data disk: tus/ (uploads not finished yet), originals/ (complete files waiting for ffmpeg),
	// work/ (one directory per running job), starts/ (per-job start counters). Jobs are named by
	// job.name: "123" for video 123, "p123" for the film of a post, whose version is 123.
	Dir string
	// BackendHost is the back-office domain. The tus entry lives on upload.<backend>.
	BackendHost string
	// Sandbox is the low-privilege user ffmpeg, ffprobe and vips run as. Nil only in tests.
	Sandbox *SandboxUser
	// DeleteOrphans turns the orphan sweep from log-only into real deletes (log-only for the first two weeks).
	DeleteOrphans bool
	Now           func() time.Time

	st      *store
	box     sandbox
	mu      sync.Mutex
	running map[job]bool
	kick    chan struct{}
	// current is the one live tus upload per slot (see preCreate); guarded by mu.
	current map[string]string
	// pending are the complete uploads whose finish failed for a reason other than the upload itself; the
	// queue finishes them again at every poll (see finish). Guarded by mu.
	pending map[string]tusd.FileInfo
	// slotLocks serialise, per upload slot, creating an upload, finishing one (check, link, 1 -> 2) and
	// the cleanup of a video's local files. One lock per busy slot, so a slow finish (ffprobe, storing an avatar) never holds up another slot. Guarded by mu.
	slotLocks map[string]*slotLock
}

type slotLock struct {
	sync.Mutex
	users int
}

func (w *Worker) lockSlot(key string) func() {
	w.mu.Lock()
	l := w.slotLocks[key]
	if l == nil {
		l = &slotLock{}
		w.slotLocks[key] = l
	}
	l.users++
	w.mu.Unlock()
	l.Lock()
	return func() {
		l.Unlock()
		w.mu.Lock()
		if l.users--; l.users == 0 {
			delete(w.slotLocks, key)
		}
		w.mu.Unlock()
	}
}

// job is one entry of the queue: a video of a folder, or the film of a post, which goes by the id of its version.
type job struct {
	post bool
	id   uint64
}

func (j job) name() string {
	if j.post {
		return "p" + strconv.FormatUint(j.id, 10)
	}
	return strconv.FormatUint(j.id, 10)
}

// slot is the upload slot the job's file arrived through.
func (j job) slot() string {
	kind := sign.KindVideo
	if j.post {
		kind = sign.KindVersion
	}
	return kind + "|" + strconv.FormatUint(j.id, 10) + "|0"
}

// parseJob reverses job.name.
func parseJob(name string) (job, bool) {
	rest, post := strings.CutPrefix(name, "p")
	id, ok := parseID(rest)
	return job{post: post, id: id}, ok
}

// Statuses of a job's row: both tables use rowUploading and rowQueued; they differ in failed.
func (j job) table() string {
	if j.post {
		return "versions"
	}
	return "videos"
}

func (j job) failed() int {
	if j.post {
		return versionFailed
	}
	return videoFailed
}

// Init creates the data directories and, with a sandbox user, proves the sandbox holds. The directories
// are traversable but not listable by the sandbox user, which only gets the files handed to it.
func (w *Worker) Init() error {
	w.st, w.box = &store{db: w.DB}, sandbox{user: w.Sandbox, tmp: filepath.Join(w.Dir, "work")}
	// Outputs the sandbox user writes must stay readable to the worker, whatever umask the service got.
	syscall.Umask(0o022)
	w.running, w.kick, w.current = map[job]bool{}, make(chan struct{}, 1), map[string]string{}
	w.pending = map[string]tusd.FileInfo{}
	w.slotLocks = map[string]*slotLock{}
	for _, d := range []string{"", "tus", "originals", "work", "starts"} {
		if err := os.MkdirAll(filepath.Join(w.Dir, d), 0o711); err != nil {
			return err
		}
		if err := os.Chmod(filepath.Join(w.Dir, d), 0o711); err != nil {
			return err
		}
	}
	if w.Sandbox != nil {
		if err := w.box.checkSandbox(context.Background()); err != nil {
			return err
		}
	}
	return w.loadCurrent()
}

func (w *Worker) original(j job) string   { return filepath.Join(w.Dir, "originals", j.name()) }
func (w *Worker) workDir(j job) string    { return filepath.Join(w.Dir, "work", j.name()) }
func (w *Worker) startsFile(j job) string { return filepath.Join(w.Dir, "starts", j.name()) }

// Kick asks the queue to look for work now instead of at the next poll.
func (w *Worker) Kick() {
	select {
	case w.kick <- struct{}{}:
	default:
	}
}

// RunQueue is the video queue. The queue is the database: every video and every film of a post in status 2. A
// restart therefore resumes on its own, and so does a crash in the middle of a job. Each round first
// finishes the pending uploads, which may queue jobs, and fails those that nobody finished in time.
func (w *Worker) RunQueue(ctx context.Context) {
	t := time.NewTicker(pollEvery)
	defer t.Stop()
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		w.finishPending(ctx)
		w.ExpireUploads(ctx)
		if err := w.fill(ctx, &wg); err != nil && ctx.Err() == nil {
			slog.Error("queue", "err", err.Error())
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-w.kick:
		}
	}
}

// ExpireUploads fails what has waited for its files for as long as the token for them was good.
func (w *Worker) ExpireUploads(ctx context.Context) {
	if n, err := w.st.expireUploads(ctx, w.Now().Add(-staleAfter).UTC().Truncate(time.Second)); err != nil && ctx.Err() == nil {
		slog.Error("expire uploads", "err", err.Error())
	} else if n > 0 {
		slog.Info("expired uploads", "videos_and_versions", n)
	}
}

func (w *Worker) fill(ctx context.Context, wg *sync.WaitGroup) error {
	jobs, err := w.st.queued(ctx)
	if err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, j := range jobs {
		if len(w.running) >= maxJobs {
			return nil
		}
		if w.running[j] {
			continue
		}
		w.running[j] = true
		wg.Add(1)
		go func() {
			defer wg.Done()
			settled := w.process(ctx, j)
			w.mu.Lock()
			delete(w.running, j)
			w.mu.Unlock()
			if settled {
				w.Kick() // its slot is free; a job that is to be retried waits for the next poll instead
			}
		}()
	}
	return nil
}

func (w *Worker) isRunning(j job) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.running[j]
}

// Process runs the queued folder video id; ProcessPost the queued film of version id.
func (w *Worker) Process(ctx context.Context, id uint64)     { w.process(ctx, job{id: id}) }
func (w *Worker) ProcessPost(ctx context.Context, id uint64) { w.process(ctx, job{post: true, id: id}) }

// process turns one queued job into its output: encrypted HLS for a folder video, a plain mp4 for a
// film of a post. Every outcome ends in exactly one of: the done status with its objects stored; the failed
// status (a verdict on the file, or too many starts); the row gone; or status 2 kept for a later start: after
// a shutdown, a crash of the tool (counted against maxStarts) or a failure of the machine, the storage or the
// database (not counted: it says nothing about the file, and must not cost the KOL the upload). In the second
// and the third, what this run stored goes too: a folder video's segments at once, the files of a post with
// the daily sweep. settled reports whether the job left the queue.
func (w *Worker) process(ctx context.Context, j job) (settled bool) {
	log := slog.With("job", j.name())
	// The queue was listed before this job was marked running, so a start just before may have settled
	// it since. Only a queued job may run: a second run would re-encode, and remove, a finished output.
	st, err := w.st.statuses(ctx, j.table(), []uint64{j.id})
	if err != nil {
		log.Error("job status", "err", err.Error())
		return false
	}
	if st[j.id] != rowQueued {
		w.cleanLocal(j)
		return true
	}
	starts, err := w.countStart(j)
	if err != nil {
		log.Error("start counter", "err", err.Error())
		return false
	}
	if starts > maxStarts {
		log.Error("too many starts, giving up", "starts", starts-1)
		return w.fail(ctx, j)
	}
	if _, err := os.Stat(w.original(j)); err != nil {
		log.Error("original missing", "err", err.Error())
		return w.fail(ctx, j)
	}
	if j.post {
		err = w.encodePost(ctx, j)
	} else {
		err = w.encode(ctx, j)
	}
	switch {
	case err == nil:
		w.cleanLocal(j)
		return true
	case ctx.Err() != nil:
		// Shutting down: this start was not a crash, so it does not count against the file.
		w.uncountStart(j, starts)
		w.box.removeTree(w.workDir(j))
		return false
	case verdict(err):
		log.Error("transcode failed", "err", err.Error())
		return w.fail(ctx, j)
	case crashed(err):
		log.Error("tool crashed, retrying at the next poll", "starts", starts, "err", err.Error())
		return false
	default:
		log.Error("transcode interrupted, retrying at the next poll", "err", err.Error())
		w.uncountStart(j, starts)
		return false
	}
}

// encode runs ffmpeg on a folder video, stores the segments and sends it to its review (2 -> 5).
func (w *Worker) encode(ctx context.Context, j job) error {
	id := j.id
	dir := w.workDir(j)
	w.box.removeTree(dir) // leftovers of a crashed start
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	defer w.box.removeTree(dir)
	key := make([]byte, 16)
	if _, err := rand.Read(key); err != nil {
		return err
	}
	if err := w.box.giveFile(w.original(j)); err != nil {
		return err
	}
	err := w.box.transcodeHLS(ctx, w.original(j), dir, key)
	if terr := w.box.takeFile(w.original(j)); err == nil {
		err = terr
	}
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	pl, err := w.readOutput(root, "index.m3u8", maxPlaylist)
	if err != nil {
		return err
	}
	segs, duration, err := validatePlaylist(string(pl))
	if err != nil {
		return err
	}
	sealed, err := media.SealContentKey(w.ContentKey, id, key)
	if err != nil {
		return err
	}
	if err := w.putSegments(ctx, id, root, segs); err != nil {
		return err
	}
	cover, err := w.autoCover(ctx, j, float64(duration)/2)
	if err != nil {
		return err
	}
	ok, err := w.st.transition(ctx, j.table(), id, videoQueued, videoFresh,
		`, duration_sec = ?, enc_key = ?, playlist = ?, cover_key = COALESCE(cover_key, ?)`, duration, sealed, string(pl), cover)
	if err != nil {
		return err
	}
	if !ok {
		// Deleted while transcoding: take back what this run stored.
		slog.Info("video gone before commit, removing its files", "video_id", id)
		w.removeUnlessLive(ctx, id)
		if cover != nil {
			w.remove(ctx, covers, id, *cover)
		}
	}
	return nil
}

// autoCover stores the picture in the middle of a video, for a cover until its KOL gives one (rule 33), and returns its name: nil
// if he has already, or if there is no such picture, which says nothing against the video.
func (w *Worker) autoCover(ctx context.Context, j job, middle float64) (*string, error) {
	given, err := w.st.names(ctx, covers, []uint64{j.id})
	if err != nil || given[j.id] != "" {
		return nil, err
	}
	webps, err := w.webps(w.original(j), 1, func(dir string) error {
		return w.box.frame(ctx, w.original(j), filepath.Join(dir, webpName(0)), middle, coverThumb)
	})
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		slog.Info("no picture in the middle of the video, it has no cover", "video_id", j.id, "err", err.Error())
		return nil, nil
	}
	key, err := w.putNew(ctx, covers, j.id, webps[0])
	return &key, err
}

// encodePost runs ffmpeg on the film of a post, stores the faststart mp4 and its poster and writes their name into the
// version (2 -> 4).
func (w *Worker) encodePost(ctx context.Context, j job) error {
	dir := w.workDir(j)
	w.box.removeTree(dir) // leftovers of a crashed start
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	defer w.box.removeTree(dir)
	if err := w.box.giveFile(w.original(j)); err != nil {
		return err
	}
	if err := w.box.giveDir(dir); err != nil {
		return err
	}
	file, err := w.box.transcodeMP4(ctx, w.original(j), dir)
	if terr := w.box.takeFile(w.original(j)); err == nil {
		err = terr
	}
	if terr := w.box.takeDir(dir); err == nil {
		err = terr
	}
	if err != nil {
		return err
	}
	v, err := w.st.version(ctx, j.id)
	if err != nil || v.status == 0 { // gone while ffmpeg ran: there is nothing to store it for
		return err
	}
	if err := w.storeFilm(ctx, v.postID, dir, &file); err != nil {
		return err
	}
	ok, err := w.st.transition(ctx, j.table(), j.id, versionProcessing, versionComplete, `, media = ?`, media.Files{&file})
	if err == nil && !ok {
		slog.Info("version gone before commit, its film is left to the daily sweep", "version_id", j.id)
	}
	return err
}

// storeFilm stores the mp4 and its poster under a new name.
func (w *Worker) storeFilm(ctx context.Context, postID uint64, dir string, file *media.File) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if file.Key, err = newKey(); err != nil {
		return err
	}
	if err := w.putOutput(ctx, w.Static, media.PostVideoObject(postID, file.Key), root, "video.mp4", "video/mp4"); err != nil {
		return err
	}
	poster, err := w.readOutput(root, "poster.webp", maxPicture)
	if err != nil {
		return err
	}
	return w.putPicture(ctx, media.PostPosterObject(postID, file.Key), media.PostKey(w.ContentKey, postID), poster)
}

// newKey is a name that no file has had: the CDN keeps what it has under a name.
func newKey() (string, error) {
	b := make([]byte, 16)
	_, err := rand.Read(b)
	return hex.EncodeToString(b), err
}

// putSegments uploads n.ts as videos/{id}/{n}.ts with a few connections in parallel.
func (w *Worker) putSegments(ctx context.Context, id uint64, root *os.Root, segs int) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	next := make(chan int)
	errs := make(chan error, uploadConns)
	var wg sync.WaitGroup
	for range uploadConns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := range next {
				err := w.putOutput(ctx, w.Videos, media.SegmentObject(id, n), root, strconv.Itoa(n)+".ts", "video/mp2t")
				if err != nil {
					errs <- err
					cancel()
					return
				}
			}
		}()
	}
feed:
	for n := range segs {
		select {
		case next <- n:
		case <-ctx.Done():
			break feed
		}
	}
	close(next)
	wg.Wait()
	select {
	case err := <-errs:
		return err
	default:
		return ctx.Err()
	}
}

// fail marks the job failed if it is still queued, then removes the segments of a folder video, see process, and the
// local files.
// It reports whether the job left the queue.
func (w *Worker) fail(ctx context.Context, j job) bool {
	if _, err := w.st.transition(ctx, j.table(), j.id, rowQueued, j.failed(), ""); err != nil {
		slog.Error("mark failed", "job", j.name(), "err", err.Error())
		return false // stays queued; the next start retries and counts against maxStarts
	}
	if !j.post {
		w.removeUnlessLive(ctx, j.id)
	}
	w.cleanLocal(j)
	return true
}

// removeUnlessLive removes the segments of a folder video once its row is gone or failed, and never otherwise: in any other
// status (above all done) they are the video. When the status cannot be read, they stay for the daily sweep, which applies
// the same rule.
func (w *Worker) removeUnlessLive(ctx context.Context, id uint64) {
	st, err := w.st.statuses(ctx, "videos", []uint64{id})
	if err != nil {
		slog.Error("video status, its segments are left to the daily sweep", "video_id", id, "err", err.Error())
		return
	}
	if s, exists := st[id]; exists && s != videoFailed {
		slog.Error("video is live, its segments stay", "video_id", id, "status", s)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	if err := media.DeletePrefix(ctx, w.Videos, media.VideoPrefix(id)); err != nil {
		slog.Error("remove segments (the daily sweep retries)", "video_id", id, "err", err.Error())
	}
}

func (w *Worker) cleanLocal(j job) {
	os.Remove(w.original(j))
	if err := w.box.removeTree(w.workDir(j)); err != nil {
		slog.Error("remove job directory", "job", j.name(), "err", err.Error())
	}
	os.Remove(w.startsFile(j))
}

// countStart records one more start of this job on disk, before ffmpeg runs, so a crash still counts.
func (w *Worker) countStart(j job) (int, error) {
	b, err := os.ReadFile(w.startsFile(j))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return 0, err
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	n++
	return n, writeFileSync(w.startsFile(j), []byte(strconv.Itoa(n)))
}

func (w *Worker) uncountStart(j job, starts int) {
	if err := writeFileSync(w.startsFile(j), []byte(strconv.Itoa(starts-1))); err != nil {
		slog.Error("start counter", "job", j.name(), "err", err.Error())
	}
}

// maxPlaylist and maxPicture bound what is read into memory (a playlist also goes to the database): 4h of
// 2s segments is under 1MB, and a webp of at most 2048x16383, made from at most 20MB, stays well under 32MB.
const (
	maxPlaylist = 4 << 20
	maxPicture  = 32 << 20
)

// readOutput and putOutput read what a sandboxed tool wrote, refusing anything but a plain file.
func (w *Worker) readOutput(root *os.Root, name string, max int64) ([]byte, error) {
	f, err := w.box.openOutput(root, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readHead(f, max)
}

func (w *Worker) putOutput(ctx context.Context, b media.Bucket, key string, root *os.Root, name, contentType string) error {
	f, err := w.box.openOutput(root, name)
	if err != nil {
		return err
	}
	defer f.Close()
	return b.Put(ctx, key, f, contentType)
}

// putPicture stores a webp in the static bucket, encrypted with the key its address will carry.
func (w *Worker) putPicture(ctx context.Context, object string, key, webp []byte) error {
	sealed, err := media.SealPicture(key, webp)
	if err != nil {
		return err
	}
	return w.Static.Put(ctx, object, bytes.NewReader(sealed), media.PictureType)
}

// writeFileSync makes the counter survive a machine crash, not only a process crash.
func writeFileSync(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
