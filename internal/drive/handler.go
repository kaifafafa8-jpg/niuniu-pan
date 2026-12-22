// Package drive is M2 (saved folders) and M3 playback (/play, m3u8, key).
package drive

import (
	"bufio"
	"errors"
	"math"
	"net/http"
	"net/url"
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
	DriveHost  string
	CDNHost    string
	CDNKey     string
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
	Kol        kolBrief  `json:"kol"`
	SavedAt    time.Time `json:"saved_at"`
	VideoCount uint64    `json:"video_count"`
}

type video struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	DurationSec *uint32 `json:"duration_sec"`
	CoverURL    *string `json:"cover_url"`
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
	res, err := h.Store.Save(r.Context(), user.FromContext(r.Context()).ID, folderID, h.Now().UTC().Truncate(time.Second))
	switch {
	case err != nil:
		httpx.WriteError(w, r, err)
	case res == saveNotFound:
		httpx.WriteError(w, r, httpx.ErrNotFound)
	case res == saveNotSavable:
		httpx.WriteError(w, r, httpx.ErrNotSavable)
	default:
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"folder_id": strconv.FormatUint(folderID, 10), "already_saved": res == saveAlready})
	}
}

func (h *Handler) ListSaves(w http.ResponseWriter, r *http.Request) {
	p, err := httpx.ParsePage(r, 2)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var after *savedRow
	if p.Cursor != nil {
		sec, err1 := strconv.ParseInt(p.Cursor[0], 10, 64)
		id, err2 := strconv.ParseUint(p.Cursor[1], 10, 64)
		if err1 != nil || err2 != nil || sec < 0 || sec > httpx.MaxDatetimeUnix {
			httpx.WriteError(w, r, httpx.InvalidArgument("cursor"))
			return
		}
		after = &savedRow{SavedAt: time.Unix(sec, 0).UTC(), FolderID: id}
	}
	rows, err := h.Store.Saves(r.Context(), user.FromContext(r.Context()).ID, after, p.Limit+1)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := httpx.List[savedFolder]{Items: []savedFolder{}}
	if len(rows) > p.Limit {
		rows = rows[:p.Limit]
		last := rows[len(rows)-1]
		c := httpx.Cursor(strconv.FormatInt(last.SavedAt.Unix(), 10), strconv.FormatUint(last.FolderID, 10))
		out.NextCursor = &c
	}
	for _, s := range rows {
		out.Items = append(out.Items, savedFolder{
			FolderID: strconv.FormatUint(s.FolderID, 10),
			Name:     s.Name,
			Kol: kolBrief{
				ID:        strconv.FormatUint(s.KolID, 10),
				Name:      s.KolName,
				AvatarURL: media.AvatarURL(h.StaticHost, s.KolID, s.AvatarKey),
			},
			SavedAt:    s.SavedAt,
			VideoCount: s.VideoCount,
		})
	}
	httpx.WriteJSON(w, http.StatusOK, out)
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

func (h *Handler) ListVideos(w http.ResponseWriter, r *http.Request) {
	folderID, ok := pathID(w, r)
	if !ok {
		return
	}
	p, err := httpx.ParsePage(r, 2)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var after videoRow
	if p.Cursor != nil {
		pos, err1 := strconv.ParseUint(p.Cursor[0], 10, 32)
		id, err2 := strconv.ParseUint(p.Cursor[1], 10, 64)
		if err1 != nil || err2 != nil {
			httpx.WriteError(w, r, httpx.InvalidArgument("cursor"))
			return
		}
		after = videoRow{Position: uint32(pos), ID: id}
	}
	rows, saved, err := h.Store.Videos(r.Context(), user.FromContext(r.Context()).ID, folderID, after, p.Limit+1)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !saved {
		httpx.WriteError(w, r, httpx.ErrNotFound)
		return
	}
	out := httpx.List[video]{Items: []video{}}
	if len(rows) > p.Limit {
		rows = rows[:p.Limit]
		last := rows[len(rows)-1]
		c := httpx.Cursor(strconv.FormatUint(uint64(last.Position), 10), strconv.FormatUint(last.ID, 10))
		out.NextCursor = &c
	}
	for _, v := range rows {
		out.Items = append(out.Items, video{ID: strconv.FormatUint(v.ID, 10), Title: v.Title, DurationSec: v.DurationSec,
			CoverURL: media.CoverURL(h.StaticHost, v.ID, v.CoverKey)})
	}
	httpx.WriteJSON(w, http.StatusOK, out)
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

// playTTL is how long a play URL, and every URL it leads to, stays valid. Membership is judged only when
// /play issues it, so this is also the grace an expiring member gets for a playback already started.
const playTTL = 6 * time.Hour

// previewSec is how much a non-member sees: segments are listed until their total reaches it.
const previewSec = 10

const (
	modeFull    = "full"
	modePreview = "preview"
)

// Play issues the signed m3u8 URL. Ban was checked by the middleware. The video must be playable and in
// a folder this user saved, so a member cannot walk sequential ids into folders they never saved.
func (h *Handler) Play(w http.ResponseWriter, r *http.Request) {
	videoID, ok := parseID(w, r, r.PathValue("video_id"))
	if !ok {
		return
	}
	u := user.FromContext(r.Context())
	found, err := h.Store.SavedPlayableVideo(r.Context(), u.ID, videoID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !found {
		httpx.WriteError(w, r, httpx.ErrNotFound)
		return
	}
	now := h.Now().UTC().Truncate(time.Second)
	mode := modePreview
	if u.IsMember(now) {
		mode = modeFull
	}
	exp := now.Add(playTTL)
	vid, uid, e := strconv.FormatUint(videoID, 10), strconv.FormatUint(u.ID, 10), strconv.FormatInt(exp.Unix(), 10)
	q := url.Values{"mode": {mode}, "uid": {uid}, "sid": {u.Sid()}, "exp": {e},
		"sig": {sign.Sign(h.M3u8Key, vid, mode, uid, u.Sid(), e)}}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"mode":       mode,
		"url":        "https://" + h.DriveHost + "/api/v1/hls/" + vid + ".m3u8?" + q.Encode(),
		"expires_at": exp,
	})
}

// HLS serves /hls/{id}.m3u8 and /hls/{id}.key; ServeMux wildcards cannot carry a suffix, so one route
// dispatches on it. Any origin may call it (third-party players, rule 13): the URL signature is the only auth.
func (h *Handler) HLS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	name := r.PathValue("name")
	if s, ok := strings.CutSuffix(name, ".m3u8"); ok {
		h.m3u8(w, r, s)
	} else if s, ok := strings.CutSuffix(name, ".key"); ok {
		h.key(w, r, s)
	} else {
		httpx.WriteError(w, r, httpx.ErrNotFound)
	}
}

func (h *Handler) m3u8(w http.ResponseWriter, r *http.Request, idStr string) {
	p, mode := hlsParams(r, idStr), r.URL.Query().Get("mode")
	if !h.authorizeHLS(w, r, p, sign.Verify(h.M3u8Key, p.sig, idStr, mode, p.uid, p.sid, p.exp)) {
		return
	}
	playlist, err := h.Store.Playlist(r.Context(), p.videoID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if playlist == nil {
		httpx.WriteError(w, r, httpx.ErrNotFound)
		return
	}
	// The key URL inherits the play window, so nothing a play URL leads to outlives it.
	kq := url.Values{"uid": {p.uid}, "sid": {p.sid}, "exp": {p.exp}, "sig": {sign.Sign(h.KeyKey, idStr, p.uid, p.sid, p.exp)}}
	keyURL := "https://" + h.DriveHost + "/api/v1/hls/" + idStr + ".key?" + kq.Encode()
	out, err := rewritePlaylist(*playlist, mode == modePreview, keyURL, func(n int) string {
		return media.SegmentURL(h.CDNHost, h.CDNKey, p.videoID, n, p.expAt)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Write([]byte(out))
}

func (h *Handler) key(w http.ResponseWriter, r *http.Request, idStr string) {
	p := hlsParams(r, idStr)
	if !h.authorizeHLS(w, r, p, sign.Verify(h.KeyKey, p.sig, idStr, p.uid, p.sid, p.exp)) {
		return
	}
	sealed, err := h.Store.EncKey(r.Context(), p.videoID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if sealed == nil {
		httpx.WriteError(w, r, httpx.ErrNotFound)
		return
	}
	k, err := media.OpenContentKey(h.ContentKey, p.videoID, sealed)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Write(k)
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

// rewritePlaylist turns the transcoder's stored playlist into what a player gets: every #EXT-X-KEY is
// replaced by one pointing at keyURL, the n-th segment (0-based, matching MEDIA-SEQUENCE 0 and the IV
// derived from it) becomes segURL(n), and the list always ends with #EXT-X-ENDLIST. In preview it stops
// right after the segment that brings the total duration to previewSec.
//
// Assumptions about ffmpeg's output, for spike T9 to confirm: one #EXTINF before each segment URI; the
// stored URIs are ignored because the n-th segment is uploaded as videos/{id}/{n}.ts; no IV attribute is
// needed (the contract derives the IV from the sequence number, so any stored IV= is dropped with its
// #EXT-X-KEY line); MPEG-TS segments only, so no #EXT-X-MAP.
func rewritePlaylist(stored string, preview bool, keyURL string, segURL func(n int) string) (string, error) {
	var b strings.Builder
	sc := bufio.NewScanner(strings.NewReader(stored))
	keyWritten, haveInf := false, false
	var total, dur float64
	n := 0
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case line == "" || strings.HasPrefix(line, "#EXT-X-KEY") || line == "#EXT-X-ENDLIST":
			continue
		case strings.HasPrefix(line, "#EXTINF:"):
			d, err := strconv.ParseFloat(strings.SplitN(line[len("#EXTINF:"):], ",", 2)[0], 64)
			// NaN would never reach previewSec and leak the whole video into a preview.
			if err != nil || !(d > 0) || math.IsInf(d, 0) {
				return "", errBadPlaylist
			}
			if !keyWritten {
				b.WriteString("#EXT-X-KEY:METHOD=AES-128,URI=\"" + keyURL + "\"\n")
				keyWritten = true
			}
			dur, haveInf = d, true
			b.WriteString(line + "\n")
		case strings.HasPrefix(line, "#"):
			b.WriteString(line + "\n")
		default:
			if !haveInf {
				return "", errBadPlaylist
			}
			b.WriteString(segURL(n) + "\n")
			n++
			total += dur
			haveInf = false
			if preview && total >= previewSec {
				b.WriteString("#EXT-X-ENDLIST\n")
				return b.String(), nil
			}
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
