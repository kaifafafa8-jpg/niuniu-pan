package discover

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/sign"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/user"
)

type Handler struct {
	Store      *Store
	Users      *user.Store
	Now        func() time.Time
	StaticHost string
	// PostDirKey derives posts' public directory names; DiscoverKey verifies discover_token.
	PostDirKey, DiscoverKey []byte
	// AuthFails is the per-IP 401 budget shared with every other 401 source.
	AuthFails *httpx.Limiter
}

type KolBrief struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	AvatarURL *string `json:"avatar_url"`
}

type FolderBrief struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Post is the contract's Post object; KolPost embeds it.
type Post struct {
	ID          string      `json:"id"`
	Kol         KolBrief    `json:"kol"`
	Text        string      `json:"text"`
	MediaType   int         `json:"media_type"`
	ImageURLs   []string    `json:"image_urls"`
	VideoURL    *string     `json:"video_url"`
	Folder      FolderBrief `json:"folder"`
	PublishedAt *time.Time  `json:"published_at"`
	Pinned      bool        `json:"pinned"`
}

// JSON renders the row. Media URLs are derived from ids (the database stores no paths).
func (p PostRow) JSON(staticHost string, postDirKey []byte) Post {
	images, video := media.PostURLs(staticHost, media.PostPrefix(p.ID, sign.PostDir(postDirKey, p.ID)), p.MediaType, p.MediaCount)
	return Post{
		ID:          strconv.FormatUint(p.ID, 10),
		Kol:         KolBrief{ID: strconv.FormatUint(p.KolID, 10), Name: p.KolName, AvatarURL: media.AvatarURL(staticHost, p.KolID, p.AvatarKey)},
		Text:        p.Text,
		MediaType:   p.MediaType,
		ImageURLs:   images,
		VideoURL:    video,
		Folder:      FolderBrief{ID: strconv.FormatUint(p.FolderID, 10), Name: p.FolderName},
		PublishedAt: p.PublishedAt,
		Pinned:      p.PinnedAt > 0,
	}
}

// Feed is GET /feed[?kol_id=]: published posts only, by (published_at, id) descending; with kol_id by
// (pinned_at, published_at, id) descending, and the cursor then holds these three.
func (h *Handler) Feed(w http.ResponseWriter, r *http.Request) {
	oneKol := r.URL.Query().Has("kol_id")
	fields := 2
	if oneKol {
		fields = 3
	}
	p, err := httpx.ParsePage(r, fields)
	var after *feedCursor
	if err == nil && p.Cursor != nil {
		after = &feedCursor{}
		c := p.Cursor
		if oneKol {
			if after.PinnedAt, err = strconv.ParseUint(c[0], 10, 64); err != nil {
				err = httpx.InvalidArgument("cursor")
			}
			c = c[1:]
		}
		if err == nil {
			after.PublishedAt, after.ID, err = httpx.ParseTimeCursor(c[0], c[1])
		}
	}
	var kolID uint64
	if err == nil && oneKol {
		if kolID, err = strconv.ParseUint(r.URL.Query().Get("kol_id"), 10, 64); err != nil || kolID == 0 {
			err = httpx.InvalidArgument("kol_id")
		}
	}
	var rows []PostRow
	if err == nil {
		rows, err = h.Store.Feed(r.Context(), kolID, after, p.Limit+1)
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := httpx.List[Post]{Items: []Post{}}
	if len(rows) > p.Limit {
		rows = rows[:p.Limit]
		last := rows[len(rows)-1]
		key := httpx.TimeCursor(*last.PublishedAt, last.ID)
		if oneKol {
			key = append([]string{strconv.FormatUint(last.PinnedAt, 10)}, key...)
		}
		c := httpx.Cursor(key...)
		out.NextCursor = &c
	}
	for _, row := range rows {
		out.Items = append(out.Items, row.JSON(h.StaticHost, h.PostDirKey))
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// GetKol is GET /kols/{id}. The token is optional here: an invalid or banned one reads as anonymous.
func (h *Handler) GetKol(w http.ResponseWriter, r *http.Request) {
	kolID, ok := kolPathID(w, r)
	if !ok {
		return
	}
	var userID uint64
	if u, err := h.tokenUser(r.Context(), r); err == nil && !u.Banned() {
		userID = u.ID
	} else if err != nil && !errors.Is(err, errBadToken) {
		httpx.WriteError(w, r, err)
		return
	}
	k, err := h.Store.Kol(r.Context(), kolID, userID)
	if errors.Is(err, ErrNotFound) {
		err = httpx.ErrNotFound
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"id": strconv.FormatUint(k.ID, 10), "name": k.Name, "avatar_url": media.AvatarURL(h.StaticHost, k.ID, k.AvatarKey),
		"bio": k.Bio, "fans": k.Fans, "followed": k.Followed,
	})
}

// Follow is PUT /kols/{id}/follow; following twice is still 204.
func (h *Handler) Follow(w http.ResponseWriter, r *http.Request) {
	h.follow(w, r, func(ctx context.Context, userID, kolID uint64) error {
		return h.Store.Follow(ctx, userID, kolID, h.Now().UTC().Truncate(time.Second))
	})
}

// Unfollow is DELETE /kols/{id}/follow; unfollowing what is not followed is still 204.
func (h *Handler) Unfollow(w http.ResponseWriter, r *http.Request) {
	h.follow(w, r, h.Store.Unfollow)
}

// follow authenticates the discover_token, rejects banned users (rule 5), then applies op.
func (h *Handler) follow(w http.ResponseWriter, r *http.Request, op func(ctx context.Context, userID, kolID uint64) error) {
	u, err := h.tokenUser(r.Context(), r)
	if errors.Is(err, errBadToken) {
		if h.AuthFails.Hit(httpx.ClientIP(r)) {
			err = httpx.ErrRateLimited
		} else {
			err = httpx.ErrUnauthenticated
		}
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.SetUserID(r.Context(), u.ID)
	if u.Banned() {
		httpx.WriteError(w, r, httpx.ErrUserBanned)
		return
	}
	kolID, ok := kolPathID(w, r)
	if !ok {
		return
	}
	if err := op(r.Context(), u.ID, kolID); err != nil {
		if errors.Is(err, ErrNotFound) {
			err = httpx.ErrNotFound
		}
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

var errBadToken = errors.New("discover token missing or invalid")

// tokenUser resolves "Authorization: Bearer uid.sig". The signature only proves the uid; the user is
// read from the database every time, so a ban applies at once.
func (h *Handler) tokenUser(ctx context.Context, r *http.Request) (*user.User, error) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	uid, sig, ok2 := strings.Cut(token, ".")
	if !ok || !ok2 || !sign.Verify(h.DiscoverKey, sig, uid) {
		return nil, errBadToken
	}
	id, err := strconv.ParseUint(uid, 10, 64)
	if err != nil {
		return nil, errBadToken
	}
	u, err := h.Users.ByID(ctx, id)
	if errors.Is(err, user.ErrNotFound) {
		return nil, errBadToken
	}
	return u, err
}

// kolPathID: an id that does not parse names no KOL, so it is NOT_FOUND.
func kolPathID(w http.ResponseWriter, r *http.Request) (uint64, bool) {
	id, err := strconv.ParseUint(r.PathValue("kol_id"), 10, 64)
	if err != nil {
		httpx.WriteError(w, r, httpx.ErrNotFound)
		return 0, false
	}
	return id, true
}
