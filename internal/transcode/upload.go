package transcode

import (
	"context"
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

// UploadHandler is the tus entry (upload.<backend>/files/). The token travels in Upload-Metadata "token"
// on creation and is stored with the upload; every later PATCH and HEAD re-verifies that stored token,
// so an upload cannot be continued after its token expired. The upload id itself is 128 random bits.
func (w *Worker) UploadHandler() (http.Handler, error) {
	store := filestore.New(filepath.Join(w.Dir, "tus"))
	store.FileModePerm = 0o600 // only the file handed to the sandbox user becomes readable to it, by chown
	composer := tusd.NewStoreComposer()
	store.UseIn(composer)
	memorylocker.New().UseIn(composer) // one transcoder instance, so in-memory locks suffice
	cors := tusd.DefaultCorsConfig
	// The pages that upload: a KOL's, and the admin's, which sets a KOL's avatar.
	cors.AllowOrigin = regexp.MustCompile("^https://(kol|admin)\\." + regexp.QuoteMeta(w.BackendHost) + "$")
	cors.ExposeHeaders = "Location, Upload-Offset, Upload-Length, Tus-Resumable"
	h, err := tusd.NewHandler(tusd.Config{
		StoreComposer: composer,
		// Absolute, because Nginx terminates TLS: from a relative path tusd would build an http:// Location
		// out of the plain request it sees, and an https page cannot follow it (mixed content).
		BasePath:                  "https://upload." + w.BackendHost + basePath,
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
				writeTusError(rw, r, cors.AllowOrigin, errNoCreationWithUpload)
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
			writeTusError(rw, r, cors.AllowOrigin, errNotFound)
			return
		}
		up, err := store.GetUpload(r.Context(), id)
		if err != nil {
			writeTusError(rw, r, cors.AllowOrigin, errNotFound)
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
			writeTusError(rw, r, cors.AllowOrigin, err)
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
func writeTusError(rw http.ResponseWriter, r *http.Request, origins *regexp.Regexp, err error) {
	var te tusd.Error
	if !errors.As(err, &te) {
		te = errInternal
	}
	if origin := r.Header.Get("Origin"); origins.MatchString(origin) {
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

// target checks that what the token names still exists and is waiting for a file. For a file of a post it also returns the
// version it is for.
func (w *Worker) target(ctx context.Context, c sign.UploadClaims) (id uint64, v version, err error) {
	id, ok := parseID(c.TargetID)
	if !ok || c.Slot != 0 && c.Kind != sign.KindVersion {
		return 0, v, errNotFound
	}
	switch c.Kind {
	case sign.KindVideo, sign.KindPicture, sign.KindCover:
		var st int
		st, err = w.st.videoStatus(ctx, id)
		switch {
		case err != nil:
		case st == 0:
			err = errNotFound
		case c.Kind != sign.KindCover && st != videoUploading, c.Kind == sign.KindCover && st == videoRefused:
			err = errState
		}
	case sign.KindAvatar, sign.KindFront:
		p := avatars
		if c.Kind == sign.KindFront {
			p = fronts
		}
		var row map[uint64]string
		if row, err = w.st.names(ctx, p, []uint64{id}); err == nil && len(row) == 0 {
			err = errNotFound
		}
	case sign.KindVersion:
		v, err = w.st.version(ctx, id)
		switch {
		case err != nil:
		case c.Slot < 0 || c.Slot >= len(v.files): // as when there is no such version
			err = errNotFound
		case !v.takes(c.Slot):
			err = errState
		}
	default:
		err = errNotFound
	}
	return id, v, err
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
	id, err := newKey()
	if err != nil {
		return tusd.HTTPResponse{}, tusd.FileInfoChanges{}, tusErr(err)
	}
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
// the outcome is final or its target has waited for 24 hours and fails. Every finish step is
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
	id, v, err := w.target(ctx, c)
	if err == nil {
		switch {
		case c.Kind == sign.KindVideo:
			err = w.finishVideo(ctx, job{id: id}, path, `, size_bytes = ?`, info.Size)
		case c.Kind == sign.KindAvatar:
			err = w.replace(ctx, avatars, avatarThumb, id, path)
		case c.Kind == sign.KindCover:
			err = w.replace(ctx, covers, coverThumb, id, path)
		case c.Kind == sign.KindFront:
			err = w.replace(ctx, fronts, squareThumb, id, path)
		case c.Kind == sign.KindPicture:
			err = w.finishPicture(ctx, id, path, info.Size)
		case v.mediaType == media.PostVideo:
			err = w.finishVideo(ctx, job{post: true, id: id}, path, "")
		default:
			err = w.finishPostImage(ctx, id, v, c.Slot, path)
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

// finishVideo checks the format (415/422, which fail the video or the version: the KOL uploads
// another), then links the file into originals/ and queues the job with a conditional 1 -> 2, which also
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
		return w.reject(ctx, j.table(), id, j.failed(), err)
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

// reject returns why a file could not be used. If that is a verdict on the file (415/422), the row that was waiting for it has
// failed (contract): the KOL uploads another.
func (w *Worker) reject(ctx context.Context, table string, id uint64, failed int, err error) error {
	if !errors.Is(err, errMediaType) && !errors.Is(err, errMediaInvalid) {
		return err
	}
	slog.Info("file rejected", "table", table, "id", id, "err", err.Error())
	if _, terr := w.st.transition(ctx, table, id, rowUploading, failed, ""); terr != nil {
		return terr
	}
	return err
}

// finishPostImage converts one image of a post to both its sizes synchronously, stores them under a new name and puts that
// into its place in the version; with the last missing one the version is complete. A rejected image (415/422) fails the
// version at once (1 -> 3). What was stored and then not named by the version is left to the daily sweep.
func (w *Worker) finishPostImage(ctx context.Context, id uint64, v version, slot int, path string) error {
	webps, file, err := w.convertImage(ctx, path, postImageThumb, postSmallThumb)
	if err != nil {
		return w.reject(ctx, "versions", id, versionFailed, err)
	}
	if file.Key, err = newKey(); err != nil {
		return err
	}
	key := media.PostKey(w.ContentKey, v.postID)
	for i, object := range []string{media.PostImageObject(v.postID, file.Key), media.PostSmallImageObject(v.postID, file.Key)} {
		if err := w.putPicture(ctx, object, key, webps[i]); err != nil {
			return err
		}
	}
	return w.st.fill(ctx, id, slot, file)
}

// finishPicture converts a picture of a folder synchronously to the large one and its square cover, and says in one UPDATE that
// it is done and what the two are called. If the row is gone by then, or has failed after its 24 hours, they are removed.
func (w *Worker) finishPicture(ctx context.Context, id uint64, path string, size int64) error {
	webps, file, err := w.convertImage(ctx, path, folderPictureThumb, squareThumb)
	if err != nil {
		return w.reject(ctx, "videos", id, videoFailed, err)
	}
	if file.Key, err = w.putNew(ctx, pictures, id, webps[0]); err != nil {
		return err
	}
	cover, err := w.putNew(ctx, covers, id, webps[1]) // another name: whoever has the address of the cover must not guess that of the picture
	if err != nil {
		return err
	}
	ok, err := w.st.transition(ctx, "videos", id, videoUploading, videoFresh, `, size_bytes = ?, picture = ?, cover_key = ?`, size, file, cover)
	if err == nil && !ok {
		w.remove(ctx, pictures, id, file.Key)
		w.remove(ctx, covers, id, cover)
		err = errNotFound
	}
	return err
}

// convertImage checks an uploaded image and converts it to webp, once per size (see imageWebps). It returns
// the webps in that order, and the width and height of the first.
func (w *Worker) convertImage(ctx context.Context, path string, sizes ...thumb) (webps [][]byte, size media.File, err error) {
	webps, err = w.webps(path, len(sizes), func(dir string) (err error) {
		size, err = w.box.imageWebps(ctx, path, dir, sizes...)
		return err
	})
	return webps, size, err
}

// webps has the sandbox make n webps out of the file in, and returns them.
func (w *Worker) webps(in string, n int, tool func(dir string) error) ([][]byte, error) {
	dir, err := os.MkdirTemp(filepath.Join(w.Dir, "work"), "image-")
	if err != nil {
		return nil, err
	}
	defer w.box.removeTree(dir)
	if err := w.box.giveFile(in); err != nil {
		return nil, err
	}
	if err := w.box.giveDir(dir); err != nil {
		return nil, err
	}
	err = tool(dir)
	if terr := errors.Join(w.box.takeDir(dir), w.box.takeFile(in)); err == nil {
		err = terr
	}
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	out := make([][]byte, n)
	for i := range out {
		if out[i], err = w.readOutput(root, webpName(i), maxPicture); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// putNew stores a webp, encrypted, under a name that no file has had, and returns the name.
func (w *Worker) putNew(ctx context.Context, p place, id uint64, webp []byte) (string, error) {
	key, err := newKey()
	if err != nil {
		return "", err
	}
	return key, w.putPicture(ctx, p.object(id, key), p.secret(w.ContentKey, id), webp)
}

// remove deletes a file that its row does not name.
func (w *Worker) remove(ctx context.Context, p place, id uint64, key string) {
	if err := w.Static.Delete(ctx, []string{p.object(id, key)}); err != nil {
		slog.Error("remove picture (the daily sweep retries)", "key", p.object(id, key), "err", err.Error())
	}
}

// replace converts an avatar or a cover synchronously into a new file (so the CDN never serves a cached old one), puts that in its
// place, then removes the old one (data rule 4). On failure all stays as it was. If the row is gone by then, or its video
// refused, the new file is removed (concurrency rule 1).
func (w *Worker) replace(ctx context.Context, p place, t thumb, id uint64, path string) error {
	webps, _, err := w.convertImage(ctx, path, t)
	if err != nil {
		slog.Info("picture rejected", "place", p.prefix, "id", id, "err", err.Error())
		return err
	}
	key, err := w.putNew(ctx, p, id, webps[0])
	if err != nil {
		return err
	}
	// Only this upload slot changes it, and it is locked. A cover taken from the video at this very moment is left to the daily sweep.
	old, err := w.st.names(ctx, p, []uint64{id})
	if err != nil {
		return err
	}
	ok, err := w.st.name(ctx, p, id, key)
	if err != nil {
		return err // the new file may stay unused; the daily sweep removes it
	}
	if !ok {
		w.remove(ctx, p, id, key)
		return errNotFound
	}
	if old[id] != "" {
		w.remove(ctx, p, id, old[id])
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
