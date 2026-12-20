// Package transcode is the transcoder process: the tus upload entry, the video queue (ffmpeg to AES-128
// HLS, upload to COS, database writes), avatars (vips to webp) and the daily cleanup.
package transcode

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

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
	// Videos is the private bucket (paid HLS); Public holds avatars.
	Videos, Public media.Bucket
	// ContentKey seals each video's HLS key into videos.enc_key; UploadKey verifies upload tokens.
	ContentKey, UploadKey []byte
	// Dir is the data disk: tus/ (partial uploads), originals/ (complete files waiting for ffmpeg),
	// work/ (one directory per running job), starts/ (per-video start counters).
	Dir string
	// Origin is the only origin the tus entry allows (https://<domain2>).
	Origin string
	// Sandbox is the low-privilege user ffmpeg, ffprobe and vips run as. Nil only in tests.
	Sandbox *SandboxUser
	// DeleteOrphans turns the orphan sweep from log-only into real deletes (log-only for the first two weeks).
	DeleteOrphans bool
	Now           func() time.Time

	st      *store
	box     sandbox
	mu      sync.Mutex
	running map[uint64]bool
	kick    chan struct{}
	// current is the one live tus upload per slot (see preCreate); guarded by mu.
	current map[string]string
	// slotLocks serialise, per upload slot, creating an upload, finishing one (check, move, 1 -> 2) and
	// the cleanup of a video's local files. One lock per busy slot, so a slow finish (ffprobe, an avatar's
	// COS upload) never holds up another slot. Guarded by mu.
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

// videoSlot is the slot key of a video's file.
func videoSlot(id uint64) string { return sign.KindVideo + "|" + strconv.FormatUint(id, 10) + "|0" }

// Init creates the data directories and, with a sandbox user, proves the sandbox holds. The directories
// are traversable but not listable by the sandbox user, which only gets the files handed to it.
func (w *Worker) Init() error {
	w.st, w.box = &store{db: w.DB}, sandbox{user: w.Sandbox, tmp: filepath.Join(w.Dir, "work")}
	// Outputs the sandbox user writes must stay readable to the worker, whatever umask the service got.
	syscall.Umask(0o022)
	w.running, w.kick, w.current = map[uint64]bool{}, make(chan struct{}, 1), map[string]string{}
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

func (w *Worker) original(id uint64) string {
	return filepath.Join(w.Dir, "originals", strconv.FormatUint(id, 10))
}
func (w *Worker) workDir(id uint64) string {
	return filepath.Join(w.Dir, "work", strconv.FormatUint(id, 10))
}
func (w *Worker) startsFile(id uint64) string {
	return filepath.Join(w.Dir, "starts", strconv.FormatUint(id, 10))
}

// Kick asks the queue to look for work now instead of at the next poll.
func (w *Worker) Kick() {
	select {
	case w.kick <- struct{}{}:
	default:
	}
}

// RunQueue is the video queue. The queue is the database: every video in status 2. A restart therefore
// resumes on its own, and so does a crash in the middle of a job.
func (w *Worker) RunQueue(ctx context.Context) {
	t := time.NewTicker(pollEvery)
	defer t.Stop()
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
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

func (w *Worker) fill(ctx context.Context, wg *sync.WaitGroup) error {
	ids, err := w.st.queued(ctx)
	if err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, id := range ids {
		if len(w.running) >= maxJobs {
			return nil
		}
		if w.running[id] {
			continue
		}
		w.running[id] = true
		wg.Add(1)
		go func() {
			defer wg.Done()
			w.Process(ctx, id)
			w.mu.Lock()
			delete(w.running, id)
			w.mu.Unlock()
			w.Kick()
		}()
	}
	return nil
}

func (w *Worker) isRunning(id uint64) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.running[id]
}

// Process turns one queued video into encrypted HLS. Every outcome ends in exactly one of: status 3 with
// its segments stored; status 4 with nothing stored; the row gone or changed, with what this run stored
// removed again (concurrency rule 1); or a shutdown, which leaves status 2 for the next start.
func (w *Worker) Process(ctx context.Context, id uint64) {
	log := slog.With("video_id", id)
	starts, err := w.countStart(id)
	if err != nil {
		log.Error("start counter", "err", err.Error())
		return
	}
	if starts > maxStarts {
		log.Error("too many starts, giving up", "starts", starts-1)
		w.fail(ctx, id)
		return
	}
	if _, err := os.Stat(w.original(id)); err != nil {
		log.Error("original missing", "err", err.Error())
		w.fail(ctx, id)
		return
	}
	err = w.encode(ctx, id)
	if ctx.Err() != nil {
		// Shutting down: this start was not a crash, so it does not count against the file.
		w.uncountStart(id, starts)
		w.box.removeTree(w.workDir(id))
		return
	}
	if err != nil {
		log.Error("transcode failed", "err", err.Error())
		w.fail(ctx, id)
		return
	}
	w.cleanLocal(id)
}

// encode runs ffmpeg, stores the segments and commits status 3.
func (w *Worker) encode(ctx context.Context, id uint64) error {
	dir := w.workDir(id)
	w.box.removeTree(dir) // leftovers of a crashed start
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	defer w.box.removeTree(dir)
	key := make([]byte, 16)
	if _, err := rand.Read(key); err != nil {
		return err
	}
	if err := w.box.giveFile(w.original(id)); err != nil {
		return err
	}
	err := w.box.transcodeHLS(ctx, w.original(id), dir, key)
	if terr := w.box.takeFile(w.original(id)); err == nil {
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
	pl, err := w.readOutput(root, "index.m3u8")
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
	ok, err := w.st.transition(ctx, id, videoQueued, videoPlayable,
		`, duration_sec = ?, enc_key = ?, playlist = ?`, duration, sealed, string(pl))
	if err != nil {
		return err
	}
	if !ok {
		// Deleted (or changed) while transcoding: take back what this run stored.
		slog.Info("video gone before commit, removing its segments", "video_id", id)
		w.removeObjects(id)
	}
	return nil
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

// fail marks the video failed if it is still queued, then removes whatever this video stored.
func (w *Worker) fail(ctx context.Context, id uint64) {
	if _, err := w.st.transition(ctx, id, videoQueued, videoFailed, ""); err != nil {
		slog.Error("mark failed", "video_id", id, "err", err.Error())
		return // stays queued; the next start retries and counts against maxStarts
	}
	w.removeObjects(id)
	w.cleanLocal(id)
}

func (w *Worker) removeObjects(id uint64) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	if err := media.DeletePrefix(ctx, w.Videos, media.VideoPrefix(id)); err != nil {
		slog.Error("remove segments (the daily sweep retries)", "video_id", id, "err", err.Error())
	}
}

func (w *Worker) cleanLocal(id uint64) {
	os.Remove(w.original(id))
	if err := w.box.removeTree(w.workDir(id)); err != nil {
		slog.Error("remove job directory", "video_id", id, "err", err.Error())
	}
	os.Remove(w.startsFile(id))
}

// countStart records one more start of this video on disk, before ffmpeg runs, so a crash still counts.
func (w *Worker) countStart(id uint64) (int, error) {
	b, err := os.ReadFile(w.startsFile(id))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return 0, err
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	n++
	return n, writeFileSync(w.startsFile(id), []byte(strconv.Itoa(n)))
}

func (w *Worker) uncountStart(id uint64, starts int) {
	if err := writeFileSync(w.startsFile(id), []byte(strconv.Itoa(starts-1))); err != nil {
		slog.Error("start counter", "video_id", id, "err", err.Error())
	}
}

// maxPlaylist bounds what is read into memory and the database; 4h of 2s segments is under 1MB.
const maxPlaylist = 4 << 20

// readOutput and putOutput read what a sandboxed tool wrote, refusing anything but a plain file.
func (w *Worker) readOutput(root *os.Root, name string) ([]byte, error) {
	f, err := w.box.openOutput(root, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readHead(f, maxPlaylist)
}

func (w *Worker) putOutput(ctx context.Context, b media.Bucket, key string, root *os.Root, name, contentType string) error {
	f, err := w.box.openOutput(root, name)
	if err != nil {
		return err
	}
	defer f.Close()
	return b.Put(ctx, key, f, contentType)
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
