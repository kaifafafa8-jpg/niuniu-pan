package transcode

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/tus/tusd/v2/pkg/filestore"
	tusd "github.com/tus/tusd/v2/pkg/handler"
	"github.com/tus/tusd/v2/pkg/memorylocker"
	expslog "golang.org/x/exp/slog"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/sign"
)

const basePath = "/files/"

// appError builds the contract's JSON error body for a tus response.
func appError(status int, code, message string) tusd.Error {
	b, _ := json.Marshal(map[string]any{"error": map[string]string{"code": code, "message": message}})
	return tusd.Error{ErrorCode: code, Message: message, HTTPResponse: tusd.HTTPResponse{
		StatusCode: status, Body: string(b), Header: tusd.HTTPHeader{"Content-Type": "application/json; charset=utf-8"},
	}}
}

var (
	errSignature            = appError(http.StatusForbidden, "SIGNATURE_INVALID", "上传凭证无效或已过期")
	errTooLarge             = appError(http.StatusRequestEntityTooLarge, "MEDIA_INVALID", "文件超过大小上限")
	errBadType              = appError(http.StatusUnsupportedMediaType, "MEDIA_INVALID", "文件格式不支持")
	errUnprocessed          = appError(http.StatusUnprocessableEntity, "MEDIA_INVALID", "文件处理失败")
	errNotFound             = appError(http.StatusNotFound, "NOT_FOUND", "不存在")
	errState                = appError(http.StatusConflict, "INVALID_STATE", "当前状态不允许上传")
	errDeferred             = appError(http.StatusBadRequest, "INVALID_ARGUMENT", "必须声明文件长度")
	errNoCreationWithUpload = appError(http.StatusBadRequest, "INVALID_ARGUMENT", "创建上传时不能带数据")
	errInternal             = appError(http.StatusInternalServerError, "INTERNAL", "服务端错误")
)

// UploadHandler is the tus entry (upload.<domain2>/files/). The token travels in Upload-Metadata "token"
// on creation and is stored with the upload; every later PATCH and HEAD re-verifies that stored token,
// so an upload cannot be continued after its token expired. The upload id itself is 128 random bits.
func (w *Worker) UploadHandler() (http.Handler, error) {
	store := filestore.New(filepath.Join(w.Dir, "tus"))
	store.FileModePerm = 0o600 // only the file handed to the sandbox user becomes readable to it, by chown
	composer := tusd.NewStoreComposer()
	store.UseIn(composer)
	memorylocker.New().UseIn(composer) // one transcoder instance, so in-memory locks suffice
	cors := tusd.DefaultCorsConfig
	origin := "https://kol." + w.DriveHost
	cors.AllowOrigin = regexp.MustCompile("^" + regexp.QuoteMeta(origin) + "$")
	cors.ExposeHeaders = "Location, Upload-Offset, Upload-Length, Tus-Resumable"
	h, err := tusd.NewHandler(tusd.Config{
		StoreComposer: composer,
		// Absolute, because Nginx terminates TLS: from a relative path tusd would build an http:// Location
		// out of the plain request it sees, and an https page cannot follow it (mixed content).
		BasePath:                  "https://upload." + w.DriveHost + basePath,
		MaxSize:                   4 << 30,
		DisableDownload:           true,
		DisableTermination:        true,
		DisableConcatenation:      true,
		Cors:                      &cors,
		Logger:                    expslog.New(expslog.NewTextHandler(io.Discard, nil)), // its lines would carry upload metadata, token included
		PreUploadCreateCallback:   w.preCreate,
		PreFinishResponseCallback: w.preFinish,
	})
	if err != nil {
		return nil, err
	}
	tus := http.StripPrefix(strings.TrimSuffix(basePath, "/"), h)
	return httpx.Log(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		// tusd would turn a POST into PATCH or HEAD after this check has looked at the method.
		r.Header.Del("X-HTTP-Method-Override")
		if r.Method == http.MethodPost && strings.Trim(r.URL.Path, "/") == strings.Trim(basePath, "/") {
			// No creation-with-upload: bytes may only arrive by PATCH to the slot's current upload.
			if r.Header.Get("Content-Type") == "application/offset+octet-stream" {
				writeTusError(rw, r, origin, errNoCreationWithUpload)
				return
			}
			tus.ServeHTTP(&tusWriter{ResponseWriter: rw}, r)
			return
		}
		if r.Method == http.MethodOptions {
			tus.ServeHTTP(&tusWriter{ResponseWriter: rw}, r)
			return
		}
		// Every other request names an upload. Its stored token is checked before tusd sees it; the id is
		// normalised the way tusd does (surrounding slashes trimmed) and must be one tusd could have made.
		id, ok := strings.CutPrefix(r.URL.Path, basePath)
		id = strings.Trim(id, "/")
		if !ok || !uploadID.MatchString(id) {
			writeTusError(rw, r, origin, errNotFound)
			return
		}
		up, err := store.GetUpload(r.Context(), id)
		if err != nil {
			writeTusError(rw, r, origin, errNotFound)
			return
		}
		info, err := up.GetInfo(r.Context())
		var c sign.UploadClaims
		if err == nil {
			c, err = w.claims(info)
		}
		if err == nil && !w.isCurrent(slotKey(c), id) {
			err = errNotFound // replaced by a newer upload of the same slot
		}
		if err != nil {
			writeTusError(rw, r, origin, err)
			return
		}
		key := slotKey(c)
		tus.ServeHTTP(&tusWriter{ResponseWriter: rw, head: r.Method == http.MethodHead, upload: id,
			replaced: func() bool { return !w.isCurrent(key, id) }}, r)
	})), nil
}

// tusWriter turns the errors tusd answers by itself, a 404 or a 500 in its own plain-text form, into the
// contract's; errors from the checks and hooks here are already the contract's JSON and pass through,
// and so does every other status. Every request tusd serves goes through it, so the 404 that
// http.StripPrefix gives a path outside /files is the contract's too. tusd's 500 body is the raw error
// text, which names the transcoder's local files, so it only goes to the log; tusd's own fixed 500s
// (read timeout, connection reset, lock timeout) are logged the same way, so a client's network failing
// mid-chunk shows up as an error line. A request admitted for an upload that a new upload of the same
// slot replaced meanwhile finds the files deleted halfway and gets either one from tusd: for it the answer
// is NOT_FOUND (tus rules), decided by whether the upload is still its slot's current one when tusd
// answers.
type tusWriter struct {
	http.ResponseWriter
	head     bool
	upload   string      // the upload the request names, for the log; "" for a creation or OPTIONS
	replaced func() bool // nil when the request names no upload
	rewrote  bool
	internal bool
}

// Unwrap lets http.ResponseController reach the connection (tusd sets read deadlines through it).
func (t *tusWriter) Unwrap() http.ResponseWriter { return t.ResponseWriter }

func (t *tusWriter) WriteHeader(code int) {
	h := t.Header()
	if code != http.StatusNotFound && code != http.StatusInternalServerError ||
		strings.HasPrefix(h.Get("Content-Type"), "application/json") {
		t.ResponseWriter.WriteHeader(code)
		return
	}
	te := errNotFound
	if code == http.StatusInternalServerError && (t.replaced == nil || !t.replaced()) {
		te, t.internal = errInternal, true
	}
	t.rewrote = true
	if t.internal && t.head {
		slog.Error("tus", "upload", t.upload, "err", "HEAD answered 500, tusd leaves the body out") // Write never comes
	}
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Del("Content-Length") // tusd's, for its own body
	t.ResponseWriter.WriteHeader(te.HTTPResponse.StatusCode)
	if !t.head {
		t.ResponseWriter.Write([]byte(te.HTTPResponse.Body))
	}
}

func (t *tusWriter) Write(b []byte) (int, error) {
	if !t.rewrote {
		return t.ResponseWriter.Write(b)
	}
	if t.internal {
		slog.Error("tus", "upload", t.upload, "err", strings.TrimSpace(string(b)))
	}
	return len(b), nil
}

// uploadID is the shape of the ids tusd's filestore generates (16 random bytes in hex).
var uploadID = regexp.MustCompile(`^[0-9a-f]{32}$`)

// writeTusError answers before tusd sees the request, so it adds the CORS header tusd would have added.
func writeTusError(rw http.ResponseWriter, r *http.Request, origin string, err error) {
	var te tusd.Error
	if !errors.As(err, &te) {
		te = errInternal
	}
	if r.Header.Get("Origin") == origin {
		rw.Header().Set("Access-Control-Allow-Origin", origin)
	}
	rw.Header().Set("Content-Type", "application/json; charset=utf-8")
	rw.Header().Set("Tus-Resumable", "1.0.0")
	rw.WriteHeader(te.HTTPResponse.StatusCode)
	if r.Method != http.MethodHead {
		rw.Write([]byte(te.HTTPResponse.Body))
	}
}

func (w *Worker) claims(info tusd.FileInfo) (sign.UploadClaims, error) {
	return w.claimsAt(info, w.Now())
}

// claimsAt with time 0 checks the signature only, for a final PATCH accepted before the token expired.
func (w *Worker) claimsAt(info tusd.FileInfo, now time.Time) (sign.UploadClaims, error) {
	c, err := sign.ParseUploadToken(w.UploadKey, info.MetaData["token"], now)
	if err != nil {
		return c, errSignature
	}
	return c, nil
}

// slotKey names what an upload fills: one kind, target and slot.
func slotKey(c sign.UploadClaims) string {
	return c.Kind + "|" + c.TargetID + "|" + strconv.Itoa(c.Slot)
}

// target checks that what the token names still exists and is waiting for a file. For a post it also
// returns the post, and the slot must be one of its media files.
func (w *Worker) target(ctx context.Context, c sign.UploadClaims) (uint64, postInfo, error) {
	id, ok := parseID(c.TargetID)
	if !ok || c.Slot != 0 && c.Kind != sign.KindPost {
		return 0, postInfo{}, errNotFound
	}
	switch c.Kind {
	case sign.KindVideo:
		st, err := w.st.videoStatus(ctx, id)
		switch {
		case err != nil:
			return 0, postInfo{}, err
		case st == 0:
			return 0, postInfo{}, errNotFound
		case st != videoUploading:
			return 0, postInfo{}, errState
		}
	case sign.KindCover:
		st, err := w.st.videoStatus(ctx, id)
		if err != nil {
			return 0, postInfo{}, err
		}
		if st == 0 {
			return 0, postInfo{}, errNotFound
		}
	case sign.KindAvatar:
		exists, _, err := w.st.avatarKey(ctx, id)
		if err != nil {
			return 0, postInfo{}, err
		}
		if !exists {
			return 0, postInfo{}, errNotFound
		}
	case sign.KindPost:
		p, err := w.st.post(ctx, id)
		switch {
		case err != nil:
			return 0, p, err
		case p.status == 0 || p.mediaType == media.PostText || c.Slot < 0 || c.Slot >= p.mediaCount:
			return 0, p, errNotFound
		case p.status != postUploading:
			return 0, p, errState
		}
		return id, p, nil
	default:
		return 0, postInfo{}, errNotFound
	}
	return id, postInfo{}, nil
}

// preCreate validates the token and the target, then makes the new upload the only one of its slot: under
// the slot's lock it picks the upload id, deletes the slot's previous upload (partial, or complete and
// pending) and records the new id as current. PATCH and HEAD answer only the current id, so however often
// a token is used it holds at most one upload on disk, and a new upload replaces an abandoned one.
func (w *Worker) preCreate(hook tusd.HookEvent) (tusd.HTTPResponse, tusd.FileInfoChanges, error) {
	c, err := w.claims(hook.Upload)
	if err == nil && hook.Upload.SizeIsDeferred {
		err = errDeferred
	}
	if err == nil && hook.Upload.Size > c.MaxBytes {
		err = errTooLarge
	}
	if err != nil {
		return tusd.HTTPResponse{}, tusd.FileInfoChanges{}, err
	}
	key := slotKey(c)
	defer w.lockSlot(key)()
	if _, _, err := w.target(hook.Context, c); err != nil {
		return tusd.HTTPResponse{}, tusd.FileInfoChanges{}, tusErr(err)
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return tusd.HTTPResponse{}, tusd.FileInfoChanges{}, tusErr(err)
	}
	id := hex.EncodeToString(b)
	if old := w.setCurrent(key, id); old != "" {
		w.removeUpload(old)
	}
	return tusd.HTTPResponse{}, tusd.FileInfoChanges{ID: id}, nil
}

// setCurrent records id as the slot's upload and returns the one it replaces ("" if none).
func (w *Worker) setCurrent(key, id string) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	old := w.current[key]
	w.current[key] = id
	return old
}

func (w *Worker) isCurrent(key, id string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.current[key] == id
}

func (w *Worker) dropCurrent(key, id string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.current[key] == id {
		delete(w.current, key)
	}
}

// removeUpload deletes an upload's files (data first: a .info left alone by a crash is dropped at the next
// start) and forgets it if it was pending.
func (w *Worker) removeUpload(id string) {
	os.Remove(filepath.Join(w.Dir, "tus", id))
	os.Remove(filepath.Join(w.Dir, "tus", id+".info"))
	w.mu.Lock()
	delete(w.pending, id)
	w.mu.Unlock()
}

// loadCurrent rebuilds the slot -> upload map after a restart from the uploads on disk; where a slot has
// several (from before a crash), the newest wins and the rest are deleted. A finished upload is removed,
// so one whose bytes all arrived was not finished (the process died, or its finish failed): it is pending.
func (w *Worker) loadCurrent() error {
	infos, err := filepath.Glob(filepath.Join(w.Dir, "tus", "*.info"))
	if err != nil {
		return err
	}
	newest := map[string]time.Time{}
	for _, path := range infos {
		b, err1 := os.ReadFile(path)
		fi, err2 := os.Stat(path)
		var info tusd.FileInfo
		if err1 != nil || err2 != nil || json.Unmarshal(b, &info) != nil {
			continue
		}
		c, err := w.claimsAt(info, time.Unix(0, 0))
		if err != nil {
			continue
		}
		data, err := os.Stat(strings.TrimSuffix(path, ".info"))
		if err != nil {
			os.Remove(path)
			continue
		}
		key := slotKey(c)
		if t, ok := newest[key]; ok && t.After(fi.ModTime()) {
			w.removeUpload(info.ID)
			continue
		}
		newest[key] = fi.ModTime()
		if old := w.setCurrent(key, info.ID); old != "" {
			w.removeUpload(old)
		}
		if data.Size() >= info.Size {
			w.pending[info.ID] = info
		}
	}
	return nil
}

// preFinish runs when the last byte arrived, before the client gets its response. It runs without the
// request's cancellation: a client that disconnects after the last byte must not turn a good upload into
// a failed one.
func (w *Worker) preFinish(hook tusd.HookEvent) (tusd.HTTPResponse, error) {
	return tusd.HTTPResponse{}, tusErr(w.finish(context.WithoutCancel(hook.Context), hook.Upload))
}

// finish processes a complete upload under its slot's lock, which serialises it against a new upload of
// the same slot and, for videos, against the cleanup of local files.
//
// The upload's files are removed once the outcome is final: success, or a contract error (the upload, its
// target or the file is refused). Any other error (database, disk, storage, a tool that could not run)
// says nothing about the upload, so its files stay and it is pending: a client resuming it is told it is
// complete, and the queue finishes it again at every poll, also after a restart (see loadCurrent), until
// the outcome is final or the daily cleanup ends it with its 24-hour token. Every finish step is
// idempotent, so a later finish picks up wherever the failed one stopped.
func (w *Worker) finish(ctx context.Context, info tusd.FileInfo) error {
	c, err := w.claimsAt(info, time.Unix(0, 0))
	if err != nil {
		w.removeUpload(info.ID)
		return err
	}
	key := slotKey(c)
	defer w.lockSlot(key)()
	if !w.isCurrent(key, info.ID) {
		w.removeUpload(info.ID)
		return errNotFound // replaced by a newer upload of the same slot
	}
	path := filepath.Join(w.Dir, "tus", info.ID)
	if _, err := os.Stat(path); err != nil {
		// Gone with the daily cleanup of stale uploads: nothing is left to finish.
		w.dropCurrent(key, info.ID)
		w.removeUpload(info.ID)
		return errNotFound
	}
	id, p, err := w.target(ctx, c)
	if err == nil {
		switch {
		case c.Kind == sign.KindVideo:
			err = w.finishVideo(ctx, job{id: id}, path, `, size_bytes = ?`, info.Size)
		case c.Kind == sign.KindAvatar:
			err = w.finishAvatar(ctx, id, path)
		case c.Kind == sign.KindCover:
			err = w.finishCover(ctx, id, path)
		case p.mediaType == media.PostVideo:
			err = w.finishVideo(ctx, job{post: true, id: id}, path, "")
		default:
			err = w.finishPostImage(ctx, id, p, c.Slot, path)
		}
	}
	if retryable(err) {
		w.mu.Lock()
		w.pending[info.ID] = info
		w.mu.Unlock()
		return err
	}
	w.dropCurrent(key, info.ID)
	w.removeUpload(info.ID)
	return err
}

// retryable is an error of the finish that says nothing about the upload: not a contract error, not a
// verdict on the file, and not a tool that crashed, overran its time limit or left bad output on it
// (retrying those at every poll would re-run them for a day). Those last three end the upload as INTERNAL.
func retryable(err error) bool {
	var te tusd.Error
	return err != nil && !errors.As(err, &te) && !errors.Is(err, errMediaType) && !errors.Is(err, errMediaInvalid) &&
		!crashed(err) && !errors.Is(err, errToolTimeout) && !errors.Is(err, errOutput)
}

// finishPending finishes the pending uploads again (see finish).
func (w *Worker) finishPending(ctx context.Context) {
	w.mu.Lock()
	infos := make([]tusd.FileInfo, 0, len(w.pending))
	for _, info := range w.pending {
		infos = append(infos, info)
	}
	w.mu.Unlock()
	for _, info := range infos {
		if err := w.finish(ctx, info); err != nil && ctx.Err() == nil {
			slog.Error("finish pending upload", "err", err.Error(), "retry", retryable(err))
		}
	}
}

// finishVideo checks the format (415/422, which fail the video or post: the KOL deletes it and uploads
// again), then links the file into originals/ and queues the job with a conditional 1 -> 2, which also
// applies set. The caller holds the slot's lock and has just seen status 1. A probe that could not run
// (timeout, tool missing) leaves the row uploading.
//
// The file is linked, not moved: until the 1 -> 2 is known to have committed, the upload keeps its own
// name for the file, so nothing is lost if it did not. Once the row is 2 the queue owns originals/, and
// the caller removes the upload's name.
func (w *Worker) finishVideo(ctx context.Context, j job, path, set string, args ...any) error {
	id := j.id
	if err := w.box.giveFile(path); err != nil {
		return err
	}
	err := w.box.probeVideo(ctx, path)
	if terr := w.box.takeFile(path); terr != nil {
		return terr
	}
	if err != nil {
		if !errors.Is(err, errMediaType) && !errors.Is(err, errMediaInvalid) {
			return err
		}
		slog.Info("video rejected", "job", j.name(), "err", err.Error())
		if _, terr := w.st.transition(ctx, j.table(), id, rowUploading, j.failed(), ""); terr != nil {
			return terr
		}
		return err
	}
	// An earlier finish of this upload may have linked it already; the row is still 1, so the queue
	// does not own originals/ yet.
	os.Remove(w.original(j))
	if err := os.Link(path, w.original(j)); err != nil {
		return err
	}
	ok, err := w.st.transition(ctx, j.table(), id, rowUploading, rowQueued, set, args...)
	if err != nil || !ok {
		// This UPDATE may have committed although its answer was lost, or an earlier one whose answer was
		// lost may have committed only now: the row decides.
		st, serr := w.st.statuses(ctx, j.table(), []uint64{id})
		switch {
		case serr == nil && st[id] == rowQueued:
		case err != nil || serr != nil:
			// Unknown, or not committed: both names stay. The queue finds the original if it did commit,
			// the next finish commits again if it did not.
			return errors.Join(err, serr)
		default:
			os.Remove(w.original(j)) // deleted or failed since target() checked
			return errNotFound
		}
	}
	w.Kick()
	return nil
}

// finishPostImage converts one image of a post to webp synchronously and stores it as image slot, then
// publishes the post if this was the last missing image. A rejected image (415/422) fails the post at
// once (1 -> 3) and removes its stored images. If the post was deleted or failed meanwhile, the image
// just stored is removed again (concurrency rule 1).
func (w *Worker) finishPostImage(ctx context.Context, postID uint64, p postInfo, slot int, path string) error {
	dir, err := w.convertImage(ctx, path, postImageThumb)
	if dir != "" {
		defer w.box.removeTree(dir)
	}
	if errors.Is(err, errMediaType) || errors.Is(err, errMediaInvalid) {
		slog.Info("post image rejected", "post_id", postID, "slot", slot, "err", err.Error())
		ok, terr := w.st.transition(ctx, "posts", postID, postUploading, postFailed, "")
		if terr != nil {
			return terr
		}
		if ok {
			w.removeObjects(job{post: true, id: postID})
		}
		return err
	}
	if err != nil {
		return err
	}
	prefix := w.postPrefix(postID)
	key := media.PostImageObject(prefix, slot)
	if err := w.putImage(ctx, dir, key); err != nil {
		return err
	}
	var status int
	if p.edit {
		status, err = w.completeEdit(ctx, postID, prefix, p.mediaCount)
	} else {
		status, _, err = w.st.completeImage(ctx, postID, func(count int) (int, error) {
			// The post's row lock is held meanwhile, blocking hide, delete and saves of it: keep it short.
			lctx, cancel := context.WithTimeout(ctx, listTimeout)
			defer cancel()
			return w.storedImages(lctx, prefix, count)
		}, w.Now().UTC().Truncate(time.Second))
	}
	if err != nil {
		return err // the post stays uploading; this image is finished again later (see finish)
	}
	switch status {
	case postUploading, postPublished, postHidden:
		// Published or hidden: a re-upload of this slot raced the post's last image. The newer file
		// stands; deleting it would delete the slot's only image (hiding must stay undoable).
		return nil
	case 0:
		err = errNotFound
	default:
		err = errState
	}
	if derr := w.Public.Delete(ctx, []string{key}); derr != nil {
		slog.Error("remove image of a gone post (the daily sweep retries)", "post_id", postID, "err", derr.Error())
	}
	return err
}

// completeEdit puts the edit row in its post's place if the image just stored was its last one, and returns
// the row's status then (0 when it is gone). The images are counted before Replace locks the published post,
// so readers' saves never wait for COS. Images finishing together all store first and count second, so the
// last one sees them all; if several do, Replace lets one through.
func (w *Worker) completeEdit(ctx context.Context, editID uint64, prefix string, count int) (int, error) {
	n, err := w.storedImages(ctx, prefix, count)
	if err != nil {
		return 0, err
	}
	if n == count {
		if _, err := w.replacePost(ctx, editID, postUploading); err != nil {
			return 0, err
		}
	}
	p, err := w.st.post(ctx, editID)
	return p.status, err
}

// listTimeout bounds the COS listing done under a post's row lock.
const listTimeout = 10 * time.Second

// storedImages counts the images 0..count-1 of a post that are in the bucket. COS is the fact: the image
// files themselves say which slots are done.
func (w *Worker) storedImages(ctx context.Context, prefix string, count int) (int, error) {
	want := map[string]bool{}
	for n := range count {
		want[media.PostImageObject(prefix, n)] = true
	}
	n := 0
	err := w.Public.List(ctx, prefix+"img/", func(o media.Object) error {
		if want[o.Key] {
			n++
		}
		return nil
	})
	return n, err
}

// convertImage checks an uploaded image and converts it to out.webp, sized by t, in a new job
// directory, which it returns ("" if none was made) for the caller to read and remove.
func (w *Worker) convertImage(ctx context.Context, path string, t thumb) (string, error) {
	dir, err := os.MkdirTemp(filepath.Join(w.Dir, "work"), "image-")
	if err != nil {
		return "", err
	}
	if err := w.box.giveFile(path); err != nil {
		return dir, err
	}
	if err := w.box.giveDir(dir); err != nil {
		return dir, err
	}
	err = w.box.imageWebp(ctx, path, filepath.Join(dir, "out.webp"), t)
	if terr := w.box.takeDir(dir); err == nil {
		err = terr
	}
	return dir, err
}

// putImage stores dir/out.webp, as written by convertImage, under key in the public bucket.
func (w *Worker) putImage(ctx context.Context, dir, key string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	return w.putOutput(ctx, w.Public, key, root, "out.webp", "image/webp")
}

// finishAvatar converts synchronously; on failure the avatar stays as it was. The old file is removed
// after the switch (data rule 4); if that fails, the orphan sweep removes it.
func (w *Worker) finishAvatar(ctx context.Context, kolID uint64, path string) error {
	dir, err := w.convertImage(ctx, path, avatarThumb)
	if dir != "" {
		defer w.box.removeTree(dir)
	}
	if err != nil {
		slog.Info("avatar rejected", "kol_id", kolID, "err", err.Error())
		return err
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return err
	}
	key := hex.EncodeToString(b) // a new name per upload, so the CDN never serves a cached old avatar
	if err := w.putImage(ctx, dir, media.AvatarObject(kolID, key)); err != nil {
		return err
	}
	_, old, err := w.st.avatarKey(ctx, kolID)
	if err != nil {
		return err
	}
	if err := w.st.setAvatarKey(ctx, kolID, key); err != nil {
		return err
	}
	if old != nil {
		if err := w.Public.Delete(ctx, []string{media.AvatarObject(kolID, *old)}); err != nil {
			slog.Error("remove old avatar (the daily sweep retries)", "kol_id", kolID, "err", err.Error())
		}
	}
	return nil
}

// finishCover converts synchronously into a new file name (so the CDN never serves a cached old cover),
// switches the video to it, then removes the old file (data rule 4; the orphan sweep retries a failed
// removal). If the video is deleted before the switch, the switch finds no row and the new file is
// removed here (concurrency rule 1); if after, the API's delete of the video's covers removes it. On
// failure the cover stays as it was.
func (w *Worker) finishCover(ctx context.Context, videoID uint64, path string) error {
	dir, err := w.convertImage(ctx, path, coverThumb)
	if dir != "" {
		defer w.box.removeTree(dir)
	}
	if err != nil {
		slog.Info("cover rejected", "video_id", videoID, "err", err.Error())
		return err
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return err
	}
	key := hex.EncodeToString(b)
	obj := media.CoverObject(videoID, key)
	if err := w.putImage(ctx, dir, obj); err != nil {
		return err
	}
	old, found, err := w.st.switchCover(ctx, videoID, key)
	if err != nil {
		return err // the new file may stay unused; the orphan sweep removes it
	}
	if !found {
		if err := w.Public.Delete(ctx, []string{obj}); err != nil {
			slog.Error("remove cover of a deleted video (the daily sweep retries)", "video_id", videoID, "err", err.Error())
		}
		return errNotFound
	}
	if old != nil {
		if err := w.Public.Delete(ctx, []string{media.CoverObject(videoID, *old)}); err != nil {
			slog.Error("remove old cover (the daily sweep retries)", "video_id", videoID, "err", err.Error())
		}
	}
	return nil
}

// tusErr passes contract errors through and turns media and unexpected errors into their responses.
func tusErr(err error) error {
	var te tusd.Error
	switch {
	case err == nil:
		return nil
	case errors.As(err, &te):
		return te
	case errors.Is(err, errMediaType):
		return errBadType
	case errors.Is(err, errMediaInvalid):
		return errUnprocessed
	}
	slog.Error("upload", "err", err.Error())
	return errInternal
}
