// Package drive is M2 (saved and bought folders) and M3 playback (/play, m3u8, key).
package drive

import (
	"bufio"
	"context"
	"errors"
	"net/http"
	"net/url"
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
	// VideoHost is the CDN of paid HLS segments in use now, VideoAuthKey its type-A auth key.
	VideoHost    func() string
	VideoAuthKey string
	// M3u8Key and KeyKey are the "m3u8" and "key" signing sub-keys; ContentKey opens videos.enc_key.
	M3u8Key    []byte
	KeyKey     []byte
	ContentKey []byte
}

type kolBrief struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	AvatarURL *string `json:"avatar_url"`
}

type savedFolder struct {
	FolderID   string    `json:"folder_id"`
	Name       string    `json:"name"`
	CoverURL   *string   `json:"cover_url"`
	Kol        kolBrief  `json:"kol"`
	SavedAt    time.Time `json:"saved_at"`
	VideoCount uint64    `json:"video_count"`
	Pinned     bool      `json:"pinned"`
	HasUpdate  bool      `json:"has_update"`
	SeenAt     time.Time `json:"seen_at"`
}

// purchase is a folder that the user has paid for. Each comes with all that its page says of the KOL: the shell reads the
// whole list and groups it itself.
type purchase struct {
	FolderID string     `json:"folder_id"`
	Name     string     `json:"name"`
	Media    post.Media `json:"media"`
	CoverURL *string    `json:"cover_url"`
	Kol      struct {
		kolBrief
		Bio    string `json:"bio"`
		Fans   uint64 `json:"fans"`
		Pinned bool   `json:"pinned"`
	} `json:"kol"`
	BoughtAt  time.Time `json:"bought_at"`
	Count     uint64    `json:"count"`
	Pinned    bool      `json:"pinned"`
	HasUpdate bool      `json:"has_update"`
	SeenAt    time.Time `json:"seen_at"`
	Down      bool      `json:"down"`
}

type picture struct {
	ID     string  `json:"id"`
	URL    *string `json:"url"`
	Width  int     `json:"width"`
	Height int     `json:"height"`
}

type video struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	DurationSec *uint32   `json:"duration_sec"`
	CoverURL    *string   `json:"cover_url"`
	ReadyAt     time.Time `json:"ready_at"`
}

func (h *Handler) kolBrief(k kolRow) kolBrief {
	return kolBrief{ID: strconv.FormatUint(k.ID, 10), Name: k.Name, AvatarURL: h.URLs.Avatar(k.ID, k.AvatarKey)}
}

func (h *Handler) video(v videoRow) video {
	return video{ID: strconv.FormatUint(v.ID, 10), Title: v.Title, DurationSec: v.DurationSec, CoverURL: h.URLs.Cover(v.ID, v.CoverKey), ReadyAt: v.ReadyAt}
}

// previewVideos is how many videos the save sheet shows; of the rest it only says how many there are.
const previewVideos = 20

// GetFolder is what the sheets show before the user saves or buys. It does not count as opening the folder.
func (h *Handler) GetFolder(w http.ResponseWriter, r *http.Request) {
	folderID, ok := pathID(w, r)
	if !ok {
		return
	}
	p, err := h.Store.Preview(r.Context(), user.FromContext(r.Context()).ID, folderID, previewVideos)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	videos := []video{}
	for _, v := range p.Videos {
		videos = append(videos, h.video(v))
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"kol": h.kolBrief(p.Kol), "name": p.Name, "count": p.Count, "videos": videos, "price": p.Price, "bought": p.Bought})
}

func (h *Handler) CreateSave(w http.ResponseWriter, r *http.Request) {
	var req struct {
		FolderID string `json:"folder_id"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	folderID, err := strconv.ParseUint(req.FolderID, 10, 64)
	if err != nil {
		httpx.WriteError(w, r, httpx.InvalidArgument("folder_id"))
		return
	}
	if err := h.Store.Save(r.Context(), user.FromContext(r.Context()).ID, folderID, h.now()); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// now is the current time as DATETIME columns store it.
func (h *Handler) now() time.Time { return h.Now().UTC().Truncate(time.Second) }

func (h *Handler) ListSaves(w http.ResponseWriter, r *http.Request) {
	listFolders(h, w, r, saved, func(f *folderRow) savedFolder {
		return savedFolder{
			FolderID:   strconv.FormatUint(f.ID, 10),
			Name:       f.Name,
			CoverURL:   h.URLs.Folder(f.ID, f.FrontKey, f.First, f.FirstCover),
			Kol:        h.kolBrief(f.Kol),
			SavedAt:    f.At,
			VideoCount: f.Count,
			Pinned:     f.Pinned,
			HasUpdate:  f.HasUpdate,
			SeenAt:     f.SeenAt,
		}
	})
}

func (h *Handler) ListPurchases(w http.ResponseWriter, r *http.Request) {
	listFolders(h, w, r, bought, func(f *folderRow) purchase {
		p := purchase{
			FolderID:  strconv.FormatUint(f.ID, 10),
			Name:      f.Name,
			Media:     f.Media,
			CoverURL:  h.URLs.Folder(f.ID, f.FrontKey, f.First, f.FirstCover),
			BoughtAt:  f.At,
			Count:     f.Count,
			Pinned:    f.Pinned,
			HasUpdate: f.HasUpdate,
			SeenAt:    f.SeenAt,
			Down:      !f.Online,
		}
		p.Kol.kolBrief, p.Kol.Bio, p.Kol.Fans, p.Kol.Pinned = h.kolBrief(f.Kol), f.Kol.Bio, f.Kol.Fans, f.Kol.Pinned
		return p
	})
}

func listFolders[T any](h *Handler, w http.ResponseWriter, r *http.Request, t table, item func(*folderRow) T) {
	p, err := httpx.ParsePage(r, 2)
	var after *folderRow
	if err == nil && p.Cursor != nil {
		after = &folderRow{}
		after.At, after.ID, err = httpx.ParseTimeCursor(p.Cursor[0], p.Cursor[1])
	}
	var rows []*folderRow
	if err == nil {
		rows, err = h.Store.Folders(r.Context(), t, user.FromContext(r.Context()).ID, after, p.Limit+1)
	}
	httpx.Respond(w, r, http.StatusOK, httpx.Cut(rows, p, func(f *folderRow) []string { return httpx.TimeCursor(f.At, f.ID) }, item), err)
}

// DeleteSave answers 204 whether or not the save existed.
func (h *Handler) DeleteSave(w http.ResponseWriter, r *http.Request) {
	folderID, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.Store.Unsave(r.Context(), user.FromContext(r.Context()).ID, folderID); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PinSave and PinPurchase pin a folder, PinKol a KOL among those the user has bought from. PUT pins, DELETE takes it back.
func (h *Handler) PinSave(w http.ResponseWriter, r *http.Request) {
	h.setPinned(w, r, "folder_id", func(ctx context.Context, userID, id uint64, pinned bool) error {
		return h.Store.SetPinned(ctx, saved, userID, id, pinned)
	})
}

func (h *Handler) PinPurchase(w http.ResponseWriter, r *http.Request) {
	h.setPinned(w, r, "folder_id", func(ctx context.Context, userID, id uint64, pinned bool) error {
		return h.Store.SetPinned(ctx, bought, userID, id, pinned)
	})
}

func (h *Handler) PinKol(w http.ResponseWriter, r *http.Request) {
	h.setPinned(w, r, "kol_id", h.Store.SetKolPinned)
}

func (h *Handler) setPinned(w http.ResponseWriter, r *http.Request, of string, set func(ctx context.Context, userID, id uint64, pinned bool) error) {
	id, ok := parseID(w, r, r.PathValue(of))
	if !ok {
		return
	}
	err := set(r.Context(), user.FromContext(r.Context()).ID, id, r.Method == http.MethodPut)
	httpx.Respond(w, r, http.StatusNoContent, nil, err)
}

// OpenSave and OpenPurchase list what is in a folder that the user has.
func (h *Handler) OpenSave(w http.ResponseWriter, r *http.Request)     { h.open(w, r, saved) }
func (h *Handler) OpenPurchase(w http.ResponseWriter, r *http.Request) { h.open(w, r, bought) }

func (h *Handler) open(w http.ResponseWriter, r *http.Request, t table) {
	folderID, ok := pathID(w, r)
	if !ok {
		return
	}
	p, err := httpx.ParsePage(r, 2)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var after *videoRow
	if p.Cursor != nil {
		pos, err1 := strconv.ParseUint(p.Cursor[0], 10, 32)
		id, err2 := strconv.ParseUint(p.Cursor[1], 10, 64)
		if err1 != nil || err2 != nil {
			httpx.WriteError(w, r, httpx.InvalidArgument("cursor"))
			return
		}
		after = &videoRow{Position: uint32(pos), ID: id}
	}
	rows, err := h.Store.Open(r.Context(), t, user.FromContext(r.Context()).ID, folderID, after, p.Limit+1)
	httpx.Respond(w, r, http.StatusOK, httpx.Cut(rows, p, func(v *videoRow) []string {
		return []string{strconv.FormatUint(uint64(v.Position), 10), strconv.FormatUint(v.ID, 10)}
	}, func(v *videoRow) any {
		if v.Picture != nil {
			return picture{strconv.FormatUint(v.ID, 10), h.URLs.Picture(v.ID, v.Picture), v.Picture.Width, v.Picture.Height}
		}
		return h.video(*v)
	}), err)
}

// pathID reads {folder_id}; an id that does not parse names no resource, so it is NOT_FOUND.
func pathID(w http.ResponseWriter, r *http.Request) (uint64, bool) {
	return parseID(w, r, r.PathValue("folder_id"))
}

func parseID(w http.ResponseWriter, r *http.Request, s string) (uint64, bool) {
	id, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		httpx.WriteError(w, r, httpx.ErrNotFound)
		return 0, false
	}
	return id, true
}

// PlayTTL is how long a play URL, and every URL it leads to, stays valid. Membership is judged only when
// /play issues it, so this is also the grace an expiring member gets for a playback already started.
const PlayTTL = 6 * time.Hour

// Play issues the signed m3u8 URL: of a free video to members only, of a bought one to its buyer. Ban was checked by the
// middleware. The video must be playable and in a folder that this user has, so a member cannot walk sequential ids into
// folders they never saved, or never paid for. That comes before membership: nobody is asked to buy a membership for a
// video that is gone.
// The URL is on the drive domain the request came to: it is the one that works for this phone.
func (h *Handler) Play(w http.ResponseWriter, r *http.Request) {
	videoID, ok := parseID(w, r, r.PathValue("video_id"))
	if !ok {
		return
	}
	u := user.FromContext(r.Context())
	free, err := h.Store.CanPlay(r.Context(), u.ID, videoID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	now := h.now()
	if free && !u.IsMember(now) {
		httpx.WriteError(w, r, httpx.ErrMemberRequired)
		return
	}
	exp := now.Add(PlayTTL)
	vid, uid, e := strconv.FormatUint(videoID, 10), strconv.FormatUint(u.ID, 10), strconv.FormatInt(exp.Unix(), 10)
	q := url.Values{"uid": {uid}, "sid": {u.Sid()}, "exp": {e}, "sig": {sign.Sign(h.M3u8Key, vid, uid, u.Sid(), e)}}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"url":        "https://" + r.Host + "/api/v1/hls/" + vid + ".m3u8?" + q.Encode(),
		"expires_at": exp,
	})
}

// hlsName takes the name of an HLS address apart: {id}.m3u8 or {id}.key. ServeMux wildcards cannot carry a suffix.
func hlsName(r *http.Request) (videoID string, isKey, ok bool) {
	name := r.PathValue("name")
	if id, ok := strings.CutSuffix(name, ".m3u8"); ok {
		return id, false, true
	}
	id, ok := strings.CutSuffix(name, ".key")
	return id, true, ok
}

// HLS serves the playlist and the key of a video. Any origin may call it (third-party players): the URL signature
// is the only auth.
func (h *Handler) HLS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	id, isKey, ok := hlsName(r)
	if !ok {
		httpx.WriteError(w, r, httpx.ErrNotFound)
		return
	}
	signKey := h.M3u8Key
	if isKey {
		signKey = h.KeyKey
	}
	p := hlsParams(r, id)
	if !h.authorizeHLS(w, r, p, sign.Verify(signKey, p.sig, id, p.uid, p.sid, p.exp)) {
		return
	}
	playlist, key, err := h.Store.Film(r.Context(), p.videoID)
	// The key URL inherits the play window, so nothing a play URL leads to outlives it.
	kq := url.Values{"uid": {p.uid}, "sid": {p.sid}, "exp": {p.exp}, "sig": {sign.Sign(h.KeyKey, id, p.uid, p.sid, p.exp)}}
	h.film(w, r, film{p.videoID, playlist, key, "https://" + r.Host + "/api/v1/hls/" + id + ".key?" + kq.Encode(), p.expAt}, isKey, err)
}

// OfficeHLS is HLS for a back office, whose login is the auth: the addresses need no signature. kolID says whose videos may
// be played, 0 means everybody's.
func (h *Handler) OfficeHLS(kolID func(r *http.Request) uint64) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, isKey, ok := hlsName(r)
		videoID, err := strconv.ParseUint(id, 10, 64)
		if !ok || err != nil {
			httpx.WriteError(w, r, httpx.ErrNotFound)
			return
		}
		playlist, key, err := h.Store.OfficeFilm(r.Context(), kolID(r), videoID)
		h.film(w, r, film{videoID, playlist, key, "https://" + r.Host + strings.TrimSuffix(r.URL.Path, ".m3u8") + ".key", h.now().Add(PlayTTL)}, isKey, err)
	}
}

// film is a video about to be played.
type film struct {
	videoID  uint64
	playlist string // as stored
	key      []byte // sealed
	keyURL   string
	exp      time.Time // of the segments' addresses
}

// film answers with the key of a video or its playlist; err is what came of reading them.
func (h *Handler) film(w http.ResponseWriter, r *http.Request, f film, isKey bool, err error) {
	contentType, body := "application/octet-stream", []byte(nil)
	if err == nil && isKey {
		body, err = media.OpenContentKey(h.ContentKey, f.videoID, f.key)
	} else if err == nil {
		host := h.VideoHost()
		var list string
		list, err = RewritePlaylist(f.playlist, f.keyURL, func(n int) string { return media.SegmentURL(host, h.VideoAuthKey, f.videoID, n, f.exp) })
		contentType, body = "application/vnd.apple.mpegurl", []byte(list)
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Write(body)
}

// hlsParam holds the signed query of an HLS URL as sent (for re-signing) and parsed (for lookups).
type hlsParam struct {
	uid, sid, exp, sig string
	videoID, userID    uint64
	expAt              time.Time
	parsed             bool
}

func hlsParams(r *http.Request, idStr string) hlsParam {
	q := r.URL.Query()
	p := hlsParam{uid: q.Get("uid"), sid: q.Get("sid"), exp: q.Get("exp"), sig: q.Get("sig")}
	videoID, err1 := strconv.ParseUint(idStr, 10, 64)
	userID, err2 := strconv.ParseUint(p.uid, 10, 64)
	expUnix, err3 := strconv.ParseInt(p.exp, 10, 64)
	p.videoID, p.userID, p.expAt = videoID, userID, time.Unix(expUnix, 0).UTC()
	p.parsed = err1 == nil && err2 == nil && err3 == nil
	return p
}

// authorizeHLS runs the contract's order for m3u8 and key: signature and expiry, then one primary-key
// read of the user for ban (B) and current session (N4). Membership is deliberately not re-judged:
// that is the 6h grace. A missing video is the caller's NOT_FOUND, after this.
func (h *Handler) authorizeHLS(w http.ResponseWriter, r *http.Request, p hlsParam, sigOK bool) bool {
	if !p.parsed || !sigOK || !h.Now().Before(p.expAt) {
		httpx.WriteError(w, r, httpx.ErrSignatureInvalid)
		return false
	}
	u, err := h.Users.ByID(r.Context(), p.userID)
	if errors.Is(err, user.ErrNotFound) {
		httpx.WriteError(w, r, httpx.ErrSignatureInvalid)
		return false
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return false
	}
	httpx.SetUserID(r.Context(), u.ID)
	if u.Banned() {
		httpx.WriteError(w, r, httpx.ErrUserBanned)
		return false
	}
	// A logged-out user has sid "", which a signed URL never matches: /play only runs with a session.
	if p.sid == "" || !sign.Equal(p.sid, u.Sid()) {
		httpx.WriteError(w, r, httpx.ErrSignatureInvalid)
		return false
	}
	return true
}

var errBadPlaylist = errors.New("stored playlist has a segment without #EXTINF")

// RewritePlaylist turns the transcoder's stored playlist into what a player gets: every #EXT-X-KEY is
// replaced by one pointing at keyURL, the n-th segment (0-based, matching MEDIA-SEQUENCE 0 and the IV
// derived from it) becomes segURL(n), and the list always ends with #EXT-X-ENDLIST.
//
// Assumptions about ffmpeg's output, for spike T9 to confirm: one #EXTINF before each segment URI; the
// stored URIs are ignored because the n-th segment is uploaded as videos/{id}/{n}.ts; no IV attribute is
// needed (the contract derives the IV from the sequence number, so any stored IV= is dropped with its
// #EXT-X-KEY line); MPEG-TS segments only, so no #EXT-X-MAP.
func RewritePlaylist(stored, keyURL string, segURL func(n int) string) (string, error) {
	var b strings.Builder
	sc := bufio.NewScanner(strings.NewReader(stored))
	keyWritten, haveInf := false, false
	n := 0
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case line == "" || strings.HasPrefix(line, "#EXT-X-KEY") || line == "#EXT-X-ENDLIST":
			continue
		case strings.HasPrefix(line, "#EXTINF:"):
			if !keyWritten {
				b.WriteString("#EXT-X-KEY:METHOD=AES-128,URI=\"" + keyURL + "\"\n")
				keyWritten = true
			}
			haveInf = true
			b.WriteString(line + "\n")
		case strings.HasPrefix(line, "#"):
			b.WriteString(line + "\n")
		default:
			if !haveInf {
				return "", errBadPlaylist
			}
			b.WriteString(segURL(n) + "\n")
			n++
			haveInf = false
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	if n == 0 {
		return "", errBadPlaylist
	}
	b.WriteString("#EXT-X-ENDLIST\n")
	return b.String(), nil
}
