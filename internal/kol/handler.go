package kol

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/sign"
)

// Upload limits (D3) and token lifetime.
const (
	maxVideoBytes  = 4 << 30
	maxAvatarBytes = 2 << 20
	uploadTTL      = 24 * time.Hour
)

type Handler struct {
	Store      *Store
	Now        func() time.Time
	StaticHost string
	// UploadURL is the transcoder's tus endpoint, https://upload.<domain2>/files/.
	UploadURL string
	// UploadKey is the "upload" signing sub-key; the transcoder verifies with the same one.
	UploadKey []byte
	// AuthFails is the per-IP 401 budget shared with the user API; LoginFails counts failed logins per
	// account+IP (5 per 10 minutes).
	AuthFails  *httpx.Limiter
	LoginFails *httpx.Limiter
	// Videos is the private bucket; objects of deleted videos are removed from it after commit.
	Videos media.Bucket
}

// dummyHash is compared against when the account does not exist, so the response time does not tell.
// It is made on first use so processes that never log a KOL in do not pay for a bcrypt at startup.
var dummyHash = sync.OnceValue(func() []byte {
	h, _ := bcrypt.GenerateFromPassword([]byte("no such account"), bcryptCost)
	return h
})

// Login counts failures per account + IP (5 per 10 minutes) and, like every 401, per IP (30 per minute).
// Both are reserved before bcrypt runs, so parallel guesses cannot all pass the checks and one IP cannot
// spend more than its budget of bcrypt CPU, and both are handed back on success. The account column is
// binary-collated, so the account matches exactly and the limiter key says nothing about which accounts
// exist.
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Account  string `json:"account"`
		Password string `json:"password"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	ip := httpx.ClientIP(r)
	ipOver, ipWindow := h.AuthFails.Reserve(ip)
	if ipOver {
		h.AuthFails.Release(ip, ipWindow)
		httpx.WriteError(w, r, httpx.ErrRateLimited)
		return
	}
	limitKey := req.Account + "|" + ip
	if utf8.RuneCountInString(req.Account) > 64 {
		limitKey = "|" + ip // no such account can exist; one shared key keeps the limiter map small
	}
	over, window := h.LoginFails.Reserve(limitKey)
	if over {
		h.LoginFails.Release(limitKey, window)
		h.AuthFails.Release(ip, ipWindow)
		httpx.WriteError(w, r, httpx.ErrRateLimited)
		return
	}
	id, hash := uint64(0), string(dummyHash())
	if utf8.RuneCountInString(req.Account) <= 64 {
		var err error
		id, hash, err = h.Store.Credentials(r.Context(), req.Account)
		if errors.Is(err, ErrNotFound) {
			hash = string(dummyHash())
		} else if err != nil {
			h.LoginFails.Release(limitKey, window)
			h.AuthFails.Release(ip, ipWindow)
			writeError(w, r, err)
			return
		}
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(req.Password)) != nil || id == 0 {
		httpx.WriteError(w, r, httpx.ErrKolLoginFailed) // both reservations stay: this was a failure
		return
	}
	h.LoginFails.Release(limitKey, window)
	h.AuthFails.Release(ip, ipWindow)
	token := randomToken()
	if err := h.Store.SetToken(r.Context(), id, hashToken(token)); err != nil {
		writeError(w, r, err)
		return
	}
	httpx.SetKolID(r.Context(), id)
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"token": token})
}

type kolKey struct{}

func kolID(r *http.Request) uint64 { return r.Context().Value(kolKey{}).(uint64) }

// Auth resolves the KOL Bearer token against kols.token_hash only (rule 16): a user session token never
// matches. Invalid tokens spend the IP's 401 budget, as on the user API.
func (h *Handler) Auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		var id uint64
		var err error = ErrNotFound
		if ok && token != "" {
			id, err = h.Store.ByToken(r.Context(), hashToken(token))
		}
		if errors.Is(err, ErrNotFound) {
			if h.AuthFails.Hit(httpx.ClientIP(r)) {
				httpx.WriteError(w, r, httpx.ErrRateLimited)
			} else {
				httpx.WriteError(w, r, httpx.ErrUnauthenticated)
			}
			return
		}
		if err != nil {
			writeError(w, r, err)
			return
		}
		httpx.SetKolID(r.Context(), id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), kolKey{}, id)))
	})
}

type kolMe struct {
	ID        string  `json:"id"`
	Account   string  `json:"account"`
	Name      string  `json:"name"`
	Bio       string  `json:"bio"`
	AvatarURL *string `json:"avatar_url"`
	FansBase  uint64  `json:"fans_base"`
	Fans      uint64  `json:"fans"`
}

func (h *Handler) GetMe(w http.ResponseWriter, r *http.Request) {
	h.writeMe(w, r)
}

func (h *Handler) writeMe(w http.ResponseWriter, r *http.Request) {
	p, err := h.Store.Profile(r.Context(), kolID(r))
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, kolMe{
		ID: strconv.FormatUint(p.ID, 10), Account: p.Account, Name: p.Name, Bio: p.Bio,
		AvatarURL: media.AvatarURL(h.StaticHost, p.ID, p.AvatarKey), FansBase: p.FansBase, Fans: p.Fans,
	})
}

func (h *Handler) PatchMe(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name *string `json:"name"`
		Bio  *string `json:"bio"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	var err error
	if req.Name != nil {
		*req.Name, err = text(*req.Name, "name", 1, 32)
	}
	if err == nil && req.Bio != nil {
		*req.Bio, err = text(*req.Bio, "bio", 0, 500)
	}
	if err == nil {
		err = h.Store.UpdateProfile(r.Context(), kolID(r), req.Name, req.Bio)
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	h.writeMe(w, r)
}

func (h *Handler) AvatarUpload(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"upload": h.upload(sign.KindAvatar, kolID(r), maxAvatarBytes)})
}

type upload struct {
	URL       string    `json:"url"`
	Token     string    `json:"token"`
	MaxBytes  int64     `json:"max_bytes"`
	ExpiresAt time.Time `json:"expires_at"`
}

// upload issues a token for slot 0 of a target; only posts (M5) use other slots.
func (h *Handler) upload(kind string, targetID uint64, maxBytes int64) upload {
	exp := h.Now().UTC().Truncate(time.Second).Add(uploadTTL)
	tok := sign.UploadToken(h.UploadKey, sign.UploadClaims{
		Kind: kind, TargetID: strconv.FormatUint(targetID, 10), MaxBytes: maxBytes, Exp: exp.Unix(),
	})
	return upload{URL: h.UploadURL, Token: tok, MaxBytes: maxBytes, ExpiresAt: exp}
}

type folder struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	PostID    *string   `json:"post_id"`
	CreatedAt time.Time `json:"created_at"`
}

func (h *Handler) ListFolders(w http.ResponseWriter, r *http.Request) {
	p, before, ok := idPage(w, r)
	if !ok {
		return
	}
	rows, err := h.Store.Folders(r.Context(), kolID(r), before, p.Limit+1)
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := httpx.List[folder]{Items: []folder{}}
	if len(rows) > p.Limit {
		rows = rows[:p.Limit]
		c := httpx.Cursor(strconv.FormatUint(rows[len(rows)-1].ID, 10))
		out.NextCursor = &c
	}
	for _, f := range rows {
		item := folder{ID: strconv.FormatUint(f.ID, 10), Name: f.Name, CreatedAt: f.CreatedAt}
		if f.PostID != nil {
			s := strconv.FormatUint(*f.PostID, 10)
			item.PostID = &s
		}
		out.Items = append(out.Items, item)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handler) CreateFolder(w http.ResponseWriter, r *http.Request) {
	name, ok := h.nameBody(w, r, "name", 64)
	if !ok {
		return
	}
	id, err := h.Store.CreateFolder(r.Context(), kolID(r), name, h.Now().UTC().Truncate(time.Second))
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]string{"id": strconv.FormatUint(id, 10), "name": name})
}

func (h *Handler) RenameFolder(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	name, ok := h.nameBody(w, r, "name", 64)
	if !ok {
		return
	}
	if err := h.Store.RenameFolder(r.Context(), kolID(r), id, name); err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"id": strconv.FormatUint(id, 10), "name": name})
}

func (h *Handler) DeleteFolder(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	videoIDs, err := h.Store.DeleteFolder(r.Context(), kolID(r), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	h.deleteObjects(videoIDs...)
	w.WriteHeader(http.StatusNoContent)
}

type kolVideo struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	DurationSec *uint32   `json:"duration_sec"`
	Status      int       `json:"status"`
	SizeBytes   uint64    `json:"size_bytes"`
	CreatedAt   time.Time `json:"created_at"`
}

func toKolVideo(v videoRow) kolVideo {
	return kolVideo{ID: strconv.FormatUint(v.ID, 10), Title: v.Title, DurationSec: v.DurationSec,
		Status: v.Status, SizeBytes: v.SizeBytes, CreatedAt: v.CreatedAt}
}

func (h *Handler) ListVideos(w http.ResponseWriter, r *http.Request) {
	folderID, ok := pathID(w, r)
	if !ok {
		return
	}
	p, after, ok := idPage(w, r)
	if !ok {
		return
	}
	rows, err := h.Store.FolderVideos(r.Context(), kolID(r), folderID, after, p.Limit+1)
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := httpx.List[kolVideo]{Items: []kolVideo{}}
	if len(rows) > p.Limit {
		rows = rows[:p.Limit]
		c := httpx.Cursor(strconv.FormatUint(rows[len(rows)-1].ID, 10))
		out.NextCursor = &c
	}
	for _, v := range rows {
		out.Items = append(out.Items, toKolVideo(v))
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handler) CreateVideo(w http.ResponseWriter, r *http.Request) {
	folderID, ok := pathID(w, r)
	if !ok {
		return
	}
	var req struct {
		Title     string `json:"title"`
		SizeBytes int64  `json:"size_bytes"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	title, err := text(req.Title, "title", 1, 128)
	if err == nil && (req.SizeBytes < 1 || req.SizeBytes > maxVideoBytes) {
		err = httpx.InvalidArgument("size_bytes")
	}
	var v videoRow
	if err == nil {
		v, err = h.Store.CreateVideo(r.Context(), kolID(r), folderID, title, uint64(req.SizeBytes), h.Now().UTC().Truncate(time.Second))
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	// The token allows exactly the declared size, so size_bytes is what the file really is.
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{
		"video":  toKolVideo(v),
		"upload": h.upload(sign.KindVideo, v.ID, req.SizeBytes),
	})
}

func (h *Handler) RenameVideo(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, r.PathValue("video_id"))
	if !ok {
		return
	}
	title, ok := h.nameBody(w, r, "title", 128)
	if !ok {
		return
	}
	v, err := h.Store.RenameVideo(r.Context(), kolID(r), id, title)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toKolVideo(v))
}

func (h *Handler) DeleteVideo(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, r.PathValue("video_id"))
	if !ok {
		return
	}
	if err := h.Store.DeleteVideo(r.Context(), kolID(r), id); err != nil {
		writeError(w, r, err)
		return
	}
	h.deleteObjects(id)
	w.WriteHeader(http.StatusNoContent)
}

// deleteObjects removes the segments of deleted videos after commit, off the request (data rule 4).
// A failure is only logged; the transcoder's daily orphan sweep removes what is left.
func (h *Handler) deleteObjects(videoIDs ...uint64) {
	if len(videoIDs) == 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		for _, id := range videoIDs {
			if err := media.DeletePrefix(ctx, h.Videos, media.VideoPrefix(id)); err != nil {
				slog.Error("delete video objects", "video_id", id, "err", err.Error())
			}
		}
	}()
}

// writeError maps the store's errors onto the contract's codes.
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		err = httpx.ErrNotFound
	case errors.Is(err, ErrFolderHasPost):
		err = httpx.ErrFolderHasPost
	}
	httpx.WriteError(w, r, err)
}

// nameBody reads {field: "..."} and validates it as a non-empty name of at most max characters.
func (h *Handler) nameBody(w http.ResponseWriter, r *http.Request, field string, max int) (string, bool) {
	var req map[string]any
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		writeError(w, r, err)
		return "", false
	}
	s, _ := req[field].(string)
	s, err := text(s, field, 1, max)
	if err != nil {
		writeError(w, r, err)
		return "", false
	}
	return s, true
}

// text trims surrounding whitespace, then requires min..max characters (MySQL VARCHAR counts characters).
func text(s, field string, min, max int) (string, error) {
	s = strings.TrimSpace(s)
	if n := utf8.RuneCountInString(s); n < min || n > max || !utf8.ValidString(s) {
		return "", httpx.InvalidArgument(field)
	}
	return s, nil
}

// idPage parses a page whose cursor is a single id.
func idPage(w http.ResponseWriter, r *http.Request) (httpx.Page, uint64, bool) {
	p, err := httpx.ParsePage(r, 1)
	var id uint64
	if err == nil && p.Cursor != nil {
		if id, err = strconv.ParseUint(p.Cursor[0], 10, 64); err != nil || id == 0 {
			err = httpx.InvalidArgument("cursor")
		}
	}
	if err != nil {
		writeError(w, r, err)
		return p, 0, false
	}
	return p, id, true
}

func pathID(w http.ResponseWriter, r *http.Request) (uint64, bool) {
	return parseID(w, r, r.PathValue("folder_id"))
}

// parseID: an id that does not parse names no resource, so it is NOT_FOUND.
func parseID(w http.ResponseWriter, r *http.Request, s string) (uint64, bool) {
	id, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		httpx.WriteError(w, r, httpx.ErrNotFound)
		return 0, false
	}
	return id, true
}

func randomToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand never fails on supported platforms; continuing would issue weak secrets.
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func hashToken(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}
