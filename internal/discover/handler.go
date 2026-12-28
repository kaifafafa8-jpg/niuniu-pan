package discover

import (
	"context"
	"encoding/base64"
	"encoding/json"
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
	Store *Store
	Users *user.Store
	Now   func() time.Time
	URLs  media.StaticURLs
	// PostDirKey derives posts' directory names; DiscoverKey verifies discover_token; CursorKey seals the cursors of the
	// recommended feed.
	PostDirKey, DiscoverKey, CursorKey []byte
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

func Brief(urls media.StaticURLs, id uint64, name string, avatarKey *string) KolBrief {
	return KolBrief{ID: strconv.FormatUint(id, 10), Name: name, AvatarURL: urls.Avatar(id, avatarKey)}
}

// Size is what the API sends of an entry of posts.media_sizes, null while the file is not there yet.
type Size struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// Sizes reads posts.media_sizes, which only the transcoder and this API write.
func Sizes(mediaSizes json.RawMessage) []*Size {
	out := []*Size{}
	json.Unmarshal(mediaSizes, &out)
	return out
}

// Post is the contract's Post object.
type Post struct {
	ID             string      `json:"id"`
	Kol            KolBrief    `json:"kol"`
	Text           string      `json:"text"`
	MediaType      int         `json:"media_type"`
	ImageURLs      []string    `json:"image_urls"`
	ImageSmallURLs []string    `json:"image_small_urls"`
	VideoURL       *string     `json:"video_url"`
	VideoPosterURL *string     `json:"video_poster_url"`
	MediaSizes     []*Size     `json:"media_sizes"`
	Folder         FolderBrief `json:"folder"`
	PublishedAt    time.Time   `json:"published_at"`
	Pinned         bool        `json:"pinned"`
	Badge          *string     `json:"badge"`
}

// top is the badge of the highest grade, the only one that users may tell from the others.
var top = "top"

const gradeTop = 1

// json renders the row. Media URLs are derived from ids (the database stores no paths).
func (p postRow) json(urls media.StaticURLs, postDirKey []byte) Post {
	m := urls.Post(p.KolID, media.PostPrefix(p.ID, sign.PostDir(postDirKey, p.ID)), p.MediaType, p.MediaCount)
	var badge *string
	if p.Grade == gradeTop {
		badge = &top
	}
	return Post{
		ID:             strconv.FormatUint(p.ID, 10),
		Kol:            Brief(urls, p.KolID, p.KolName, p.AvatarKey),
		Text:           p.Text,
		MediaType:      p.MediaType,
		ImageURLs:      m.Images,
		ImageSmallURLs: m.SmallImages,
		VideoURL:       m.Video,
		VideoPosterURL: m.Poster,
		MediaSizes:     Sizes(p.MediaSizes),
		Folder:         FolderBrief{ID: strconv.FormatUint(p.FolderID, 10), Name: p.FolderName},
		PublishedAt:    p.PublishedAt,
		Pinned:         p.PinnedAt > 0,
		Badge:          badge,
	}
}

// Feed is GET /feed[?kol_id= | ?following=1]: published posts only, by (rank_at, id) descending; following by
// (published_at, id), and with kol_id by (pinned_at, published_at, id), and the cursor then holds these three. Only
// following needs a user.
func (h *Handler) Feed(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	oneKol, following := q.Has("kol_id"), q.Has("following")
	ranked := !oneKol && !following
	if following && (oneKol || q.Get("following") != "1") {
		httpx.WriteError(w, r, httpx.InvalidArgument("following"))
		return
	}
	var u *user.User
	if following {
		var ok bool
		if u, ok = h.auth(w, r); !ok {
			return
		}
	}
	p, after, err := h.parseFeedPage(r, oneKol, ranked)
	var kolID uint64
	if err == nil && oneKol {
		if kolID, err = strconv.ParseUint(q.Get("kol_id"), 10, 64); err != nil || kolID == 0 {
			err = httpx.InvalidArgument("kol_id")
		}
	}
	var rows []postRow
	if err == nil && following {
		rows, err = h.Store.FollowingFeed(r.Context(), u.ID, after, p.Limit+1)
	} else if err == nil {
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
		at := last.PublishedAt
		if ranked {
			at = last.RankAt
		}
		key := httpx.TimeCursor(at, last.ID)
		if oneKol {
			key = append([]string{strconv.FormatUint(last.PinnedAt, 10)}, key...)
		}
		if ranked { // sealed: rank_at less published_at, which stands in the same answer, is the grade, and that is for the staff only
			key = []string{base64.RawURLEncoding.EncodeToString(sign.Seal(h.CursorKey, []byte(strings.Join(key, "|")), nil))}
		}
		c := httpx.Cursor(key...)
		out.NextCursor = &c
	}
	for _, row := range rows {
		out.Items = append(out.Items, row.json(h.URLs, h.PostDirKey))
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// parseFeedPage reads limit and cursor; the cursor is nil on the first page.
func (h *Handler) parseFeedPage(r *http.Request, oneKol, ranked bool) (httpx.Page, *feedCursor, error) {
	fields := 2
	if oneKol {
		fields = 3
	} else if ranked {
		fields = 1
	}
	p, err := httpx.ParsePage(r, fields)
	if err != nil || p.Cursor == nil {
		return p, nil, err
	}
	var after feedCursor
	c := p.Cursor
	if ranked {
		sealed, _ := base64.RawURLEncoding.DecodeString(c[0])
		text, err := sign.Open(h.CursorKey, sealed, nil)
		if err != nil {
			return p, nil, httpx.InvalidArgument("cursor")
		}
		c = strings.Split(string(text), "|")
	}
	if oneKol {
		if after.PinnedAt, err = strconv.ParseUint(c[0], 10, 64); err != nil {
			return p, nil, httpx.InvalidArgument("cursor")
		}
		c = c[1:]
	}
	after.At, after.ID, err = httpx.ParseTimeCursor(c[0], c[1])
	return p, &after, err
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

// GetKol is GET /kols/{id}, and with it the user has seen what is new of this KOL. The token is optional here: an invalid
// or banned one reads as anonymous.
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
	if err == nil && k.Followed {
		err = h.Store.MarkSeen(r.Context(), userID, kolID, h.Now().UTC().Truncate(time.Second))
	}
	if errors.Is(err, ErrNotFound) {
		err = httpx.ErrNotFound
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"id": strconv.FormatUint(k.ID, 10), "name": k.Name, "avatar_url": h.URLs.Avatar(k.ID, k.AvatarKey),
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

// auth requires a discover_token of a user who is not banned (rule 5); if there is none, it has answered.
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
