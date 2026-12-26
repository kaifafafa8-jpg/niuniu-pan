package kol

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/discover"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/posts"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/sign"
)

// Upload limits (D3) and token lifetime.
const (
	maxVideoBytes     = 4 << 30
	maxAvatarBytes    = 2 << 20
	maxPostImageBytes = 20 << 20
	maxPostVideoBytes = 50 << 20
	maxCoverBytes     = 20 << 20
	uploadTTL         = 24 * time.Hour
)

type Handler struct {
	Store *Store
	Now   func() time.Time
	URLs  media.StaticURLs
	// UploadURL is the transcoder's tus endpoint, https://upload.<backend>/files/.
	UploadURL string
	// UploadKey is the "upload" signing sub-key; the transcoder verifies with the same one.
	UploadKey []byte
	// AuthFails is the per-IP 401 budget shared with the user API; LoginFails counts failed logins per
	// account+IP (5 per 10 minutes).
	AuthFails  *httpx.Limiter
	LoginFails *httpx.Limiter
	// Videos holds paid HLS; objects of deleted videos are removed from it after commit.
	Videos media.Bucket
	// Static is the bucket behind the static domain; media of deleted posts are removed from it after
	// commit. PostDirKey derives a post's directory name there.
	Static     media.Bucket
	PostDirKey []byte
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
		AvatarURL: h.URLs.Avatar(p.ID, p.AvatarKey), FansBase: p.FansBase, Fans: p.Fans,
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
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"upload": h.upload(sign.KindAvatar, kolID(r), 0, maxAvatarBytes)})
}

type upload struct {
	URL       string    `json:"url"`
	Token     string    `json:"token"`
	MaxBytes  int64     `json:"max_bytes"`
	ExpiresAt time.Time `json:"expires_at"`
}

// upload issues a token for one slot of a target; only posts use slots other than 0.
func (h *Handler) upload(kind string, targetID uint64, slot int, maxBytes int64) upload {
	exp := h.Now().UTC().Truncate(time.Second).Add(uploadTTL)
	tok := sign.UploadToken(h.UploadKey, sign.UploadClaims{
		Kind: kind, TargetID: strconv.FormatUint(targetID, 10), Slot: slot, MaxBytes: maxBytes, Exp: exp.Unix(),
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
	CoverURL    *string   `json:"cover_url"`
	Status      int       `json:"status"`
	SizeBytes   uint64    `json:"size_bytes"`
	CreatedAt   time.Time `json:"created_at"`
}

func (h *Handler) toKolVideo(v videoRow) kolVideo {
	return kolVideo{ID: strconv.FormatUint(v.ID, 10), Title: v.Title, DurationSec: v.DurationSec,
		CoverURL: h.URLs.Cover(v.ID, v.CoverKey), Status: v.Status, SizeBytes: v.SizeBytes, CreatedAt: v.CreatedAt}
}

func (h *Handler) ListVideos(w http.ResponseWriter, r *http.Request) {
	folderID, ok := pathID(w, r)
	if !ok {
		return
	}
	p, err := httpx.ParsePage(r, 2)
	var after videoCursor
	if err == nil && p.Cursor != nil {
		after, err = parseVideoCursor(p.Cursor)
	}
	if err != nil {
		writeError(w, r, err)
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
		last := rows[len(rows)-1]
		c := videoCursorString(last.Position, last.ID)
		out.NextCursor = &c
	}
	for _, v := range rows {
		out.Items = append(out.Items, h.toKolVideo(v))
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// parseVideoCursor reads the (position, id) cursor of a folder's video list.
func parseVideoCursor(c []string) (videoCursor, error) {
	pos, err1 := strconv.ParseUint(c[0], 10, 32)
	id, err2 := strconv.ParseUint(c[1], 10, 64)
	if err1 != nil || err2 != nil {
		return videoCursor{}, httpx.InvalidArgument("cursor")
	}
	return videoCursor{Position: uint32(pos), ID: id}, nil
}

// videoCursorString is the cursor after a video at this position.
func videoCursorString(position uint32, id uint64) string {
	return httpx.Cursor(strconv.FormatUint(uint64(position), 10), strconv.FormatUint(id, 10))
}

// SetVideoOrder takes the whole folder's order at once ({video_ids: [...]}, up to 32KB). A list that is
// not exactly the folder's videos is INVALID_STATE: the KOL's screen is stale and must reload.
func (h *Handler) SetVideoOrder(w http.ResponseWriter, r *http.Request) {
	folderID, ok := pathID(w, r)
	if !ok {
		return
	}
	// Raw first, so a body that is JSON but whose video_ids is not an array of strings names video_ids.
	var req struct {
		VideoIDs json.RawMessage `json:"video_ids"`
	}
	if err := httpx.DecodeLargeJSON(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	var strs []string
	if json.Unmarshal(req.VideoIDs, &strs) != nil || strs == nil {
		writeError(w, r, httpx.InvalidArgument("video_ids"))
		return
	}
	ids := make([]uint64, len(strs))
	for i, s := range strs {
		id, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			writeError(w, r, httpx.InvalidArgument("video_ids"))
			return
		}
		ids[i] = id
	}
	if err := h.Store.SetVideoOrder(r.Context(), kolID(r), folderID, ids); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// CoverUpload issues a token for one cover of one of this KOL's videos, in any status.
func (h *Handler) CoverUpload(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, r.PathValue("video_id"))
	if !ok {
		return
	}
	if err := h.Store.OwnsVideo(r.Context(), kolID(r), id); err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"upload": h.upload(sign.KindCover, id, 0, maxCoverBytes)})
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
		"video":  h.toKolVideo(v),
		"upload": h.upload(sign.KindVideo, v.ID, 0, req.SizeBytes),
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
	httpx.WriteJSON(w, http.StatusOK, h.toKolVideo(v))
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

// deleteObjects removes the segments and covers of deleted videos after commit, off the request (data
// rule 4). A failure is only logged; the transcoder's daily orphan sweep removes what is left.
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
			if err := media.DeletePrefix(ctx, h.Static, media.CoverPrefix(id)); err != nil {
				slog.Error("delete video cover", "video_id", id, "err", err.Error())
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
	case errors.Is(err, ErrInvalidState):
		err = httpx.ErrInvalidState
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

// kolPost is Post plus what only its KOL sees: its status, and that of its edit while there is one.
type kolPost struct {
	discover.Post
	Status     int  `json:"status"`
	EditStatus *int `json:"edit_status"`
}

func (h *Handler) toKolPost(p postRow) kolPost {
	return kolPost{Post: p.JSON(h.URLs, h.PostDirKey), Status: p.Status, EditStatus: p.EditStatus}
}

func (h *Handler) ListPosts(w http.ResponseWriter, r *http.Request) {
	p, err := httpx.ParsePage(r, 2)
	var after *postCursor
	if err == nil && p.Cursor != nil {
		after = &postCursor{}
		after.SortTime, after.ID, err = httpx.ParseTimeCursor(p.Cursor[0], p.Cursor[1])
	}
	var rows []postRow
	if err == nil {
		rows, err = h.Store.Posts(r.Context(), kolID(r), after, p.Limit+1)
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := httpx.List[kolPost]{Items: []kolPost{}}
	if len(rows) > p.Limit {
		rows = rows[:p.Limit]
		last := rows[len(rows)-1]
		c := httpx.Cursor(httpx.TimeCursor(last.SortTime, last.ID)...)
		out.NextCursor = &c
	}
	for _, row := range rows {
		out.Items = append(out.Items, h.toKolPost(row))
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// postBody is the content part of a request that creates or edits a post.
type postBody struct {
	Text       string `json:"text"`
	MediaType  *int   `json:"media_type"`
	MediaCount *int   `json:"media_count"`
}

// content applies the contract's checks (rules 20, 21): a text post needs text; media_count is 0 for text,
// 1-9 for images and 1 for a video.
func (b postBody) content() (postContent, error) {
	var c postContent
	if b.MediaType == nil || *b.MediaType < media.PostText || *b.MediaType > media.PostVideo {
		return c, httpx.InvalidArgument("media_type")
	}
	limits := map[int][2]int{media.PostText: {0, 0}, media.PostImages: {1, 9}, media.PostVideo: {1, 1}}[*b.MediaType]
	if b.MediaCount == nil || *b.MediaCount < limits[0] || *b.MediaCount > limits[1] {
		return c, httpx.InvalidArgument("media_count")
	}
	minText := 0
	if *b.MediaType == media.PostText {
		minText = 1
	}
	text, err := text(b.Text, "text", minText, 2000)
	if err != nil {
		return c, err
	}
	return postContent{Text: text, MediaType: *b.MediaType, MediaCount: *b.MediaCount}, nil
}

// postUploads issues one upload token per media file of a post from slot first on: slot n is image n, or
// slot 0 the video. The token's max_bytes is the per-file limit.
func (h *Handler) postUploads(postID uint64, c postContent, first int) []upload {
	maxBytes := int64(maxPostImageBytes)
	if c.MediaType == media.PostVideo {
		maxBytes = maxPostVideoBytes
	}
	out := []upload{}
	for slot := first; slot < c.MediaCount; slot++ {
		out = append(out, h.upload(sign.KindPost, postID, slot, maxBytes))
	}
	return out
}

func (h *Handler) CreatePost(w http.ResponseWriter, r *http.Request) {
	var req struct {
		FolderID string `json:"folder_id"`
		postBody
	}
	if err := httpx.DecodeLargeJSON(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	folderID, err := strconv.ParseUint(req.FolderID, 10, 64)
	if err != nil {
		writeError(w, r, httpx.InvalidArgument("folder_id"))
		return
	}
	c, err := req.content()
	var p postRow
	if err == nil {
		p, err = h.Store.CreatePost(r.Context(), kolID(r), folderID, c, h.Now().UTC().Truncate(time.Second))
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"post": h.toKolPost(p), "uploads": h.postUploads(p.ID, c, 0)})
}

// EditPost republishes a post with new content. keep lists the current files that stay, by their place in
// the post; they come first in the new version, followed by the files still to be uploaded.
func (h *Handler) EditPost(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, r.PathValue("post_id"))
	if !ok {
		return
	}
	var req struct {
		postBody
		Keep []int `json:"keep"`
	}
	if err := httpx.DecodeLargeJSON(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	c, err := req.content()
	var cur postRow
	if err == nil {
		cur, err = h.Store.Post(r.Context(), kolID(r), id)
	}
	// A post's media never change under its id, so what is read here still holds in the edit below.
	if err == nil && !validKeep(req.Keep, cur, c) {
		err = httpx.InvalidArgument("keep")
	}
	var p postRow
	uploads := []upload{}
	if err == nil {
		if len(req.Keep) == cur.MediaCount && len(req.Keep) == c.MediaCount { // media unchanged (none: both are text)
			var ended *uint64
			p, ended, err = h.Store.RepublishPost(r.Context(), kolID(r), id, c.Text, h.Now().UTC().Truncate(time.Second))
			if err == nil {
				h.deletePostObjects(ended)
			}
		} else {
			p, uploads, err = h.editMedia(r.Context(), kolID(r), id, c, req.Keep)
		}
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"post": h.toKolPost(p), "uploads": uploads})
}

// validKeep: the places kept must rise (files keep their order), exist, fit into the new version and be of
// its type.
func validKeep(keep []int, cur postRow, c postContent) bool {
	if keep == nil || len(keep) > c.MediaCount || len(keep) > 0 && c.MediaType != cur.MediaType {
		return false
	}
	last := -1
	for _, n := range keep {
		if n <= last || n >= cur.MediaCount {
			return false
		}
		last = n
	}
	return true
}

// editMedia makes the new version a row of its own with its own directory, because files are cached
// by the CDN under their names: the kept images are copied there before any upload token goes out. If
// nothing is left to upload the new version replaces the post at once, otherwise the transcoder does so
// after the last file and the post is returned as it still is.
func (h *Handler) editMedia(ctx context.Context, kolID, postID uint64, c postContent, keep []int) (postRow, []upload, error) {
	editID, ended, err := h.Store.CreateEdit(ctx, kolID, postID, c, keep, h.Now().UTC().Truncate(time.Second))
	if err != nil {
		return postRow{}, nil, err
	}
	h.deletePostObjects(ended)
	uploads := h.postUploads(editID, c, len(keep))
	from, to := h.postPrefix(postID), h.postPrefix(editID)
	for i, n := range keep {
		err := h.Static.Copy(ctx, media.PostImageObject(from, n), media.PostImageObject(to, i))
		if err == nil {
			err = h.Static.Copy(ctx, media.PostSmallImageObject(from, n), media.PostSmallImageObject(to, i))
		}
		if err != nil {
			if h.dropEdit(editID) {
				err = ErrNotFound // the images went with the post, deleted or edited again meanwhile
			}
			return postRow{}, nil, err
		}
	}
	if len(uploads) > 0 {
		p, err := h.Store.Post(ctx, kolID, postID)
		if err != nil {
			h.dropEdit(editID) // the answer has no tokens, so nothing can be uploaded
		}
		return p, uploads, err
	}
	old, err := posts.Replace(ctx, h.Store.DB, editID, discover.StatusUploading, h.Now().UTC().Truncate(time.Second))
	if err != nil {
		h.dropEdit(editID)
		return postRow{}, nil, err
	}
	if old == 0 {
		return postRow{}, nil, ErrNotFound // deleted or edited again meanwhile, and the edit row with it
	}
	h.deletePostObjects(&old)
	p, err := h.Store.Post(ctx, kolID, editID)
	return p, uploads, err
}

// dropEdit undoes an edit that failed on the way. It does not use the request's context, whose end may be
// the failure. What it cannot do now, the daily expiry and sweep do. It reports whether the edit row was
// gone already.
func (h *Handler) dropEdit(editID uint64) (gone bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	dropped, err := h.Store.DropEdit(ctx, editID)
	if err != nil {
		slog.Error("drop failed edit", "post_id", editID, "err", err.Error())
	}
	if dropped {
		h.deletePostObjects(&editID)
	}
	return err == nil && !dropped
}

func (h *Handler) SetPostHidden(w http.ResponseWriter, r *http.Request) {
	h.setPostFlag(w, r, "hidden", h.Store.SetHidden)
}

func (h *Handler) SetPostPinned(w http.ResponseWriter, r *http.Request) {
	h.setPostFlag(w, r, "pinned", func(ctx context.Context, kolID, postID uint64, pinned bool) (postRow, error) {
		return h.Store.SetPinned(ctx, kolID, postID, pinned, h.Now())
	})
}

// setPostFlag reads {field: true|false} and answers with the post after set.
func (h *Handler) setPostFlag(w http.ResponseWriter, r *http.Request, field string,
	set func(ctx context.Context, kolID, postID uint64, on bool) (postRow, error)) {
	id, ok := parseID(w, r, r.PathValue("post_id"))
	if !ok {
		return
	}
	var req map[string]any
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	on, ok := req[field].(bool)
	if !ok {
		writeError(w, r, httpx.InvalidArgument(field))
		return
	}
	p, err := set(r.Context(), kolID(r), id, on)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, h.toKolPost(p))
}

func (h *Handler) DeletePost(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, r.PathValue("post_id"))
	if !ok {
		return
	}
	editID, err := h.Store.DeletePost(r.Context(), kolID(r), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	h.deletePostObjects(&id, editID)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) postPrefix(id uint64) string {
	return media.PostPrefix(id, sign.PostDir(h.PostDirKey, id))
}

// deletePostObjects removes the media of deleted posts rows after commit, off the request (data rule 4);
// nil ids are skipped. A failure is only logged: the daily sweep removes what is left.
func (h *Handler) deletePostObjects(ids ...*uint64) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		for _, id := range ids {
			if id == nil {
				continue
			}
			if err := media.DeletePrefix(ctx, h.Static, h.postPrefix(*id)); err != nil {
				slog.Error("delete post objects (the daily sweep retries)", "post_id", *id, "err", err.Error())
			}
		}
	}()
}
