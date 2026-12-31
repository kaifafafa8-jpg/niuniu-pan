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
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/sign"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/user"
)

type Handler struct {
	Store *Store
	Users *user.Store
	Now   func() time.Time
	URLs  media.StaticURLs
	// DiscoverKey verifies discover_token.
	DiscoverKey []byte
	// AuthFails is the per-IP 401 budget shared with every other 401 source.
	AuthFails *httpx.Limiter
}

type KolBrief struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	AvatarURL *string `json:"avatar_url"`
}

func Brief(urls media.StaticURLs, id uint64, name string, avatarKey *string) KolBrief {
	return KolBrief{ID: strconv.FormatUint(id, 10), Name: name, AvatarURL: urls.Avatar(id, avatarKey)}
}

type size struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// Post is the contract's Post object. Its id is also that of its folder.
type Post struct {
	ID             string     `json:"id"`
	Kol            KolBrief   `json:"kol"`
	Kind           post.Kind  `json:"kind"`
	Media          post.Media `json:"media"`
	Count          int        `json:"count"`
	Price          *int       `json:"price"`
	Owned          bool       `json:"owned"`
	Text           string     `json:"text"`
	MediaType      int        `json:"media_type"`
	ImageURLs      []*string  `json:"image_urls"`
	ImageSmallURLs []*string  `json:"image_small_urls"`
	VideoURL       *string    `json:"video_url"`
	VideoPosterURL *string    `json:"video_poster_url"`
	MediaSizes     []size     `json:"media_sizes"`
	FolderName     string     `json:"folder_name"`
	PublishedAt    time.Time  `json:"published_at"`
	Pinned         bool       `json:"pinned"`
	Badge          *string    `json:"badge"`
}

// top is the badge of the highest grade, the only one that users may tell from the others.
var top = "top"

const gradeTop = 1

func (h *Handler) post(p FeedRow, owned bool) Post {
	m := h.URLs.Post(p.ID, p.MediaType, p.Media)
	sizes := []size{}
	for _, f := range p.Media { // all of them are there, or the post would not have passed
		sizes = append(sizes, size{f.Width, f.Height})
	}
	var badge *string
	if p.Grade == gradeTop {
		badge = &top
	}
	return Post{
		ID:             strconv.FormatUint(p.ID, 10),
		Kol:            Brief(h.URLs, p.KolID, p.KolName, p.AvatarKey),
		Kind:           p.Kind,
		Media:          p.FolderMedia,
		Count:          p.Count,
		Price:          p.Price,
		Owned:          owned,
		Text:           p.Text,
		MediaType:      p.MediaType,
		ImageURLs:      m.Images,
		ImageSmallURLs: m.SmallImages,
		VideoURL:       m.Video,
		VideoPosterURL: m.Poster,
		MediaSizes:     sizes,
		FolderName:     p.FolderName,
		PublishedAt:    p.PublishedAt,
		Pinned:         p.PinnedAt > 0,
		Badge:          badge,
	}
}

// Feed is GET /feed[?kol_id=[&kind=] | ?following=1]. A cursor holds what the feed goes by (see Store): (rank_at, id), of
// following (published_at, id), with kol_id (pinned_at, published_at, id), and of a KOL's paid posts (shelf, id). Only
// following needs a user; of the others he learns which folders he has.
func (h *Handler) Feed(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	oneKol, following, kind := q.Has("kol_id"), q.Has("following"), post.ParseKind(q.Get("kind"))
	if following && (oneKol || q.Get("following") != "1") {
		httpx.WriteError(w, r, httpx.InvalidArgument("following"))
		return
	}
	if q.Has("kind") && (!oneKol || kind != post.Resource && kind != post.Paid) {
		httpx.WriteError(w, r, httpx.InvalidArgument("kind"))
		return
	}
	var userID uint64
	var err error
	if following {
		u, ok := h.auth(w, r)
		if !ok {
			return
		}
		userID = u.ID
	} else {
		userID, err = h.viewer(r)
	}
	byShelf := kind == post.Paid
	fields := 2
	if oneKol && !byShelf {
		fields = 3
	}
	var p httpx.Page
	if err == nil {
		p, err = httpx.ParsePage(r, fields)
	}
	var after *Cursor
	if err == nil && p.Cursor != nil {
		after = &Cursor{}
		c, wrong := p.Cursor, error(nil)
		if byShelf {
			after.Shelf, wrong = strconv.ParseUint(c[0], 10, 64)
			c = []string{"0", c[1]}
		} else if oneKol {
			after.PinnedAt, wrong = strconv.ParseUint(c[0], 10, 64)
			c = c[1:]
		}
		if after.At, after.ID, err = httpx.ParseTimeCursor(c[0], c[1]); wrong != nil {
			err = httpx.InvalidArgument("cursor")
		}
	}
	var kolID uint64
	if err == nil && oneKol {
		if kolID, err = strconv.ParseUint(q.Get("kol_id"), 10, 64); err != nil || kolID == 0 {
			err = httpx.InvalidArgument("kol_id")
		}
	}
	var rows []FeedRow
	if err == nil && following {
		rows, err = h.Store.FollowingFeed(r.Context(), userID, after, p.Limit+1)
	} else if err == nil {
		rows, err = h.Store.Feed(r.Context(), kolID, kind, after, p.Limit+1)
	}
	var owned map[uint64]bool
	if err == nil {
		owned, err = h.Store.Owned(r.Context(), userID, rows)
	}
	httpx.Respond(w, r, http.StatusOK, httpx.Cut(rows, p, func(last FeedRow) []string {
		switch {
		case byShelf:
			return []string{strconv.FormatUint(last.Shelf, 10), strconv.FormatUint(last.ID, 10)}
		case oneKol:
			return append([]string{strconv.FormatUint(last.PinnedAt, 10)}, httpx.TimeCursor(last.PublishedAt, last.ID)...)
		case following:
			return httpx.TimeCursor(last.PublishedAt, last.ID)
		}
		return httpx.TimeCursor(*last.RankAt, last.ID)
	}, func(row FeedRow) Post { return h.post(row, owned[row.ID]) }), err)
}

// viewer is the user whose token came with a request that needs none, else 0: an invalid or banned one reads as anonymous.
func (h *Handler) viewer(r *http.Request) (uint64, error) {
	u, err := h.tokenUser(r.Context(), r)
	if errors.Is(err, errBadToken) || err == nil && u.Banned() {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return u.ID, nil
}

// ListFollows is GET /follows: the KOLs this user follows, all of them.
func (h *Handler) ListFollows(w http.ResponseWriter, r *http.Request) {
	u, ok := h.auth(w, r)
	if !ok {
		return
	}
	rows, err := h.Store.Follows(r.Context(), u.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	type followed struct {
		KolBrief
		HasNew bool `json:"has_new"`
	}
	items := []followed{}
	for _, k := range rows {
		items = append(items, followed{Brief(h.URLs, k.ID, k.Name, k.AvatarKey), k.HasNew})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// GetKol is GET /kols/{id}, and with it the user has seen what is new of this KOL. The token is optional.
func (h *Handler) GetKol(w http.ResponseWriter, r *http.Request) {
	kolID, ok := kolPathID(w, r)
	if !ok {
		return
	}
	userID, err := h.viewer(r)
	var k *kolPage
	if err == nil {
		k, err = h.Store.Kol(r.Context(), kolID, userID)
	}
	if err == nil && k.Followed {
		err = h.Store.MarkSeen(r.Context(), userID, kolID)
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"id": strconv.FormatUint(k.ID, 10), "name": k.Name, "avatar_url": h.URLs.Avatar(k.ID, k.AvatarKey),
		"bio": k.Bio, "fans": k.Fans, "followed": k.Followed, "kinds": k.Kinds,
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

// auth requires a discover_token of a user who is not banned; if there is none, it has answered.
func (h *Handler) auth(w http.ResponseWriter, r *http.Request) (*user.User, bool) {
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
		return nil, false
	}
	httpx.SetUserID(r.Context(), u.ID)
	if u.Banned() {
		httpx.WriteError(w, r, httpx.ErrUserBanned)
		return nil, false
	}
	return u, true
}

func (h *Handler) follow(w http.ResponseWriter, r *http.Request, op func(ctx context.Context, userID, kolID uint64) error) {
	u, ok := h.auth(w, r)
	if !ok {
		return
	}
	kolID, ok := kolPathID(w, r)
	if !ok {
		return
	}
	if err := op(r.Context(), u.ID, kolID); err != nil {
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
