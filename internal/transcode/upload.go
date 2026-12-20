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
	errSignature   = appError(http.StatusForbidden, "SIGNATURE_INVALID", "上传凭证无效或已过期")
	errTooLarge    = appError(http.StatusRequestEntityTooLarge, "MEDIA_INVALID", "文件超过大小上限")
	errBadType     = appError(http.StatusUnsupportedMediaType, "MEDIA_INVALID", "文件格式不支持")
	errUnprocessed = appError(http.StatusUnprocessableEntity, "MEDIA_INVALID", "文件处理失败")
	errNotFound    = appError(http.StatusNotFound, "NOT_FOUND", "不存在")
	errState       = appError(http.StatusConflict, "INVALID_STATE", "当前状态不允许上传")
	errDeferred    = appError(http.StatusBadRequest, "INVALID_ARGUMENT", "必须声明文件长度")
	errInternal    = appError(http.StatusInternalServerError, "INTERNAL", "服务端错误")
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
	cors.AllowOrigin = regexp.MustCompile("^" + regexp.QuoteMeta(w.Origin) + "$")
	cors.ExposeHeaders = "Location, Upload-Offset, Upload-Length, Tus-Resumable"
	h, err := tusd.NewHandler(tusd.Config{
		StoreComposer:             composer,
		BasePath:                  basePath,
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
		if r.Method == http.MethodOptions || r.Method == http.MethodPost && strings.Trim(r.URL.Path, "/") == strings.Trim(basePath, "/") {
			tus.ServeHTTP(rw, r)
			return
		}
		// Every other request names an upload. Its stored token is checked before tusd sees it; the id is
		// normalised the way tusd does (surrounding slashes trimmed) and must be one tusd could have made.
		id, ok := strings.CutPrefix(r.URL.Path, basePath)
		id = strings.Trim(id, "/")
		if !ok || !uploadID.MatchString(id) {
			writeTusError(rw, r, w.Origin, errNotFound)
			return
		}
		up, err := store.GetUpload(r.Context(), id)
		if err != nil {
			writeTusError(rw, r, w.Origin, errNotFound)
			return
		}
		info, err := up.GetInfo(r.Context())
		if err == nil {
			_, err = w.claims(info)
		}
		if err != nil {
			writeTusError(rw, r, w.Origin, err)
			return
		}
		tus.ServeHTTP(rw, r)
	})), nil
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
	c, err := sign.ParseUploadToken(w.UploadKey, info.MetaData["token"], w.Now())
	if err != nil {
		return c, errSignature
	}
	return c, nil
}

// target checks that what the token names still exists and is waiting for a file.
func (w *Worker) target(ctx context.Context, c sign.UploadClaims) (uint64, error) {
	id, ok := parseID(c.TargetID)
	if !ok || c.Slot != 0 {
		return 0, errNotFound
	}
	switch c.Kind {
	case sign.KindVideo:
		st, err := w.st.videoStatus(ctx, id)
		switch {
		case err != nil:
			return 0, err
		case st == 0:
			return 0, errNotFound
		case st != videoUploading:
			return 0, errState
		}
	case sign.KindAvatar:
		exists, _, err := w.st.avatarKey(ctx, id)
		if err != nil {
			return 0, err
		}
		if !exists {
			return 0, errNotFound
		}
	default:
		return 0, errNotFound // posts arrive with M5
	}
	return id, nil
}

func (w *Worker) preCreate(hook tusd.HookEvent) (tusd.HTTPResponse, tusd.FileInfoChanges, error) {
	c, err := w.claims(hook.Upload)
	if err == nil && hook.Upload.SizeIsDeferred {
		err = errDeferred
	}
	if err == nil && hook.Upload.Size > c.MaxBytes {
		err = errTooLarge
	}
	if err == nil {
		_, err = w.target(hook.Context, c)
	}
	if err == nil {
		err = w.supersede(c)
	}
	return tusd.HTTPResponse{}, tusd.FileInfoChanges{}, tusErr(err)
}

// supersede deletes unfinished uploads for the same target and slot: a new upload replaces them. So one
// token can hold at most one partial file on disk, however often it is used.
func (w *Worker) supersede(c sign.UploadClaims) error {
	dir := filepath.Join(w.Dir, "tus")
	infos, err := filepath.Glob(filepath.Join(dir, "*.info"))
	if err != nil {
		return err
	}
	for _, path := range infos {
		b, err := os.ReadFile(path)
		if err != nil {
			continue // finished or superseded concurrently
		}
		var info tusd.FileInfo
		if json.Unmarshal(b, &info) != nil {
			continue
		}
		old, err := sign.ParseUploadToken(w.UploadKey, info.MetaData["token"], time.Unix(0, 0))
		if err == nil && old.Kind == c.Kind && old.TargetID == c.TargetID && old.Slot == c.Slot {
			os.Remove(strings.TrimSuffix(path, ".info"))
			os.Remove(path)
		}
	}
	return nil
}

// preFinish runs when the last byte arrived, before the client gets its response. Whatever happens, the
// tus copy is gone afterwards: moved to originals/ for a video, or deleted.
//
// It runs without the request's cancellation: a client that disconnects after sending the last byte must
// not turn a good upload into a failed video.
func (w *Worker) preFinish(hook tusd.HookEvent) (tusd.HTTPResponse, error) {
	ctx := context.WithoutCancel(hook.Context)
	path := hook.Upload.Storage[filestore.StorageKeyPath]
	defer os.Remove(path)
	defer os.Remove(hook.Upload.Storage[filestore.StorageKeyInfoPath])
	c, err := w.claims(hook.Upload)
	if err != nil {
		return tusd.HTTPResponse{}, err
	}
	if c.Kind == sign.KindVideo {
		if id, ok := parseID(c.TargetID); ok {
			defer w.lockVideo(id)()
		}
	}
	id, err := w.target(ctx, c)
	if err == nil {
		if c.Kind == sign.KindVideo {
			err = w.finishVideo(ctx, id, path, hook.Upload.Size)
		} else {
			err = w.finishAvatar(ctx, id, path)
		}
	}
	return tusd.HTTPResponse{}, tusErr(err)
}

// finishVideo checks the format (415/422, which fail the video: the KOL deletes it and uploads again),
// then moves the file to originals/ and queues it with a conditional 1 -> 2. The caller holds the video's
// lock and has just seen status 1, so no other finish of this video is between the check and the move.
// A probe that could not run (timeout, missing tool) is INTERNAL and leaves the video uploading.
func (w *Worker) finishVideo(ctx context.Context, id uint64, path string, size int64) error {
	if err := w.box.give(path); err != nil {
		return err
	}
	if err := w.box.probeVideo(ctx, path); err != nil {
		if !errors.Is(err, errMediaType) && !errors.Is(err, errMediaInvalid) {
			return err
		}
		slog.Info("video rejected", "video_id", id, "err", err.Error())
		if _, terr := w.st.transition(ctx, id, videoUploading, videoFailed, ""); terr != nil {
			return terr
		}
		return err
	}
	if err := os.Rename(path, w.original(id)); err != nil {
		return err
	}
	ok, err := w.st.transition(ctx, id, videoUploading, videoQueued, `, size_bytes = ?`, size)
	if err != nil || !ok {
		os.Remove(w.original(id)) // deleted since target() checked; under the lock nothing else moved a file here
		if err == nil {
			err = errNotFound
		}
		return err
	}
	w.Kick()
	return nil
}

// finishAvatar converts synchronously; on failure the avatar stays as it was. The old file is removed
// after the switch (data rule 4); if that fails, the orphan sweep removes it.
func (w *Worker) finishAvatar(ctx context.Context, kolID uint64, path string) error {
	dir, err := os.MkdirTemp(filepath.Join(w.Dir, "work"), "avatar-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	out := filepath.Join(dir, "avatar.webp")
	if err := w.box.give(path); err != nil {
		return err
	}
	if err := w.box.give(dir); err != nil {
		return err
	}
	err = w.box.avatarWebp(ctx, path, out)
	if terr := w.box.take(dir); err == nil {
		err = terr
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
	if err := putOutput(ctx, w.Public, media.AvatarObject(kolID, key), out, "image/webp"); err != nil {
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
