package kol

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/discover"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/review"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/sign"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/staff"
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
	// Videos holds paid HLS; objects of deleted videos are removed from it after commit.
	Videos media.Bucket
	Posts  review.PostFiles
	Films  review.Films
	// FindHost is where users see the KOL's page now.
	FindHost func() string
}

func (h *Handler) now() time.Time { return h.Now().UTC().Truncate(time.Second) }

type kolMe struct {
	ID        string  `json:"id"`
	Account   string  `json:"account"`
	Name      string  `json:"name"`
	Bio       string  `json:"bio"`
	AvatarURL *string `json:"avatar_url"`
	FansBase  uint64  `json:"fans_base"`
	Fans      uint64  `json:"fans"`
	Find      string  `json:"find"`
}

func (h *Handler) GetMe(w http.ResponseWriter, r *http.Request) {
	h.writeMe(w, r)
}

func (h *Handler) writeMe(w http.ResponseWriter, r *http.Request) {
	p, err := h.Store.Profile(r.Context(), staff.ID(r))
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, kolMe{
		ID: strconv.FormatUint(p.ID, 10), Account: p.Account, Name: p.Name, Bio: p.Bio,
		AvatarURL: h.URLs.Avatar(p.ID, p.AvatarKey), FansBase: p.FansBase, Fans: p.Fans, Find: "https://" + h.FindHost(),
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
		*req.Name, err = httpx.Text(*req.Name, "name", 1, 32)
	}
	if err == nil && req.Bio != nil {
		*req.Bio, err = httpx.Text(*req.Bio, "bio", 0, 500)
	}
	if err == nil {
		err = h.Store.UpdateProfile(r.Context(), staff.ID(r), req.Name, req.Bio)
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	h.writeMe(w, r)
}

func (h *Handler) AvatarUpload(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"upload": h.Avatar(staff.ID(r))})
}

// Avatar is also for the admin office, where an admin may set it.
func (h *Handler) Avatar(kolID uint64) upload {
	return h.upload(sign.KindAvatar, kolID, 0, maxAvatarBytes)
}

type upload struct {
	URL       string    `json:"url"`
	Token     string    `json:"token"`
	MaxBytes  int64     `json:"max_bytes"`
	ExpiresAt time.Time `json:"expires_at"`
}

// upload issues a token for one slot of a target; only posts use slots other than 0.
func (h *Handler) upload(kind string, targetID uint64, slot int, maxBytes int64) upload {
	exp := h.now().Add(uploadTTL)
	tok := sign.UploadToken(h.UploadKey, sign.UploadClaims{
		Kind: kind, TargetID: strconv.FormatUint(targetID, 10), Slot: slot, MaxBytes: maxBytes, Exp: exp.Unix(),
	})
	return upload{URL: h.UploadURL, Token: tok, MaxBytes: maxBytes, ExpiresAt: exp}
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
	if err := h.Store.RenameFolder(r.Context(), staff.ID(r), id, name); err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"id": strconv.FormatUint(id, 10), "name": name})
}

type kolVideo struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	DurationSec *uint32   `json:"duration_sec"`
	CoverURL    *string   `json:"cover_url"`
	Status      int       `json:"status"`
	SizeBytes   uint64    `json:"size_bytes"`
	CreatedAt   time.Time `json:"created_at"`
	Reason      *string   `json:"reason"`
}

func (h *Handler) toKolVideo(v videoRow) kolVideo {
	return kolVideo{ID: strconv.FormatUint(v.ID, 10), Title: v.Title, DurationSec: v.DurationSec,
		CoverURL: h.URLs.Cover(v.ID, v.CoverKey), Status: v.Status, SizeBytes: v.SizeBytes, CreatedAt: v.CreatedAt, Reason: v.Reason}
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
	rows, err := h.Store.FolderVideos(r.Context(), staff.ID(r), folderID, after, p.Limit+1)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, httpx.Cut(rows, p, func(v videoRow) []string {
		return []string{strconv.FormatUint(uint64(v.Position), 10), strconv.FormatUint(v.ID, 10)}
	}, h.toKolVideo))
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
	if err := h.Store.SetVideoOrder(r.Context(), staff.ID(r), folderID, ids); err != nil {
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
	if err := h.Store.OwnsVideo(r.Context(), staff.ID(r), id); err != nil {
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
	title, err := httpx.Text(req.Title, "title", 1, 128)
	if err == nil && (req.SizeBytes < 1 || req.SizeBytes > maxVideoBytes) {
		err = httpx.InvalidArgument("size_bytes")
	}
	var v videoRow
	if err == nil {
		v, err = h.Store.CreateVideo(r.Context(), staff.ID(r), folderID, title, uint64(req.SizeBytes), h.now())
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
	v, err := h.Store.RenameVideo(r.Context(), staff.ID(r), id, title)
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
	if err := h.Store.DeleteVideo(r.Context(), staff.ID(r), id); err != nil {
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
			if err := media.DeletePrefix(ctx, h.Posts.Bucket, media.CoverPrefix(id)); err != nil {
				slog.Error("delete video cover", "video_id", id, "err", err.Error())
			}
		}
	}()
}

// writeError maps the store's errors onto the contract's codes.
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, review.ErrNotFound):
		err = httpx.ErrNotFound
	case errors.Is(err, review.ErrInvalidState):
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
	s, err := httpx.Text(s, field, 1, max)
	if err != nil {
		writeError(w, r, err)
		return "", false
	}
	return s, true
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

// kolContent is one version of a post. Its files are null where they have not arrived.
type kolContent struct {
	Status         int              `json:"status"`
	Reason         *string          `json:"reason"`
	Text           string           `json:"text"`
	MediaType      int              `json:"media_type"`
	ImageURLs      []*string        `json:"image_urls"`
	ImageSmallURLs []*string        `json:"image_small_urls"`
	VideoURL       *string          `json:"video_url"`
	VideoPosterURL *string          `json:"video_poster_url"`
	MediaSizes     []*discover.Size `json:"media_sizes"`
}

// kolPost is a post with its folder, whose id it goes by. The grade is no part of it, and nor is any other sign that there
// are grades (contract "审核").
type kolPost struct {
	ID         string `json:"id"`
	FolderName string `json:"folder_name"`
	List       string `json:"list"`
	Version    string `json:"version"`
	kolContent
	Draft       *kolContent `json:"draft"`
	SentAt      *time.Time  `json:"sent_at"`
	SavedAt     time.Time   `json:"saved_at"`
	PublishedAt *time.Time  `json:"published_at"`
	Pinned      bool        `json:"pinned"`
	WasLive     bool        `json:"was_live"`
	Videos      videoCounts `json:"videos"`
	Todo        *string     `json:"todo"`
}

type videoCounts struct {
	Uploading  int `json:"uploading"`
	Processing int `json:"processing"`
	Failed     int `json:"failed"`
	Fresh      int `json:"fresh"`
	Live       int `json:"live"`
	Refused    int `json:"refused"`
}

func id(n uint64) string { return strconv.FormatUint(n, 10) }

func (h *Handler) toKolPost(p postRow) kolPost {
	out := kolPost{ID: id(p.ID), FolderName: p.Name, List: p.list(), Version: id(p.saved().ID), kolContent: h.content(p.KolID, p.PostStatus, p.Post),
		SavedAt: p.SavedAt, PublishedAt: p.PublishedAt, Pinned: p.Pinned, WasLive: p.WasLive,
		Videos: videoCounts{p.Count[1], p.Count[2], p.Count[4], p.Count[5], p.Count[3], p.Count[6]}}
	if p.DraftStatus != 0 {
		draft := h.content(p.KolID, p.DraftStatus, p.Draft)
		out.Draft = &draft
	}
	if p.Waits() {
		out.SentAt = p.SentAt
	}
	if todo := p.Todo(); todo != "" {
		out.Todo = &todo
	}
	return out
}

func (h *Handler) content(kolID uint64, status int, c content) kolContent {
	m := h.URLs.Post(kolID, h.Posts.Prefix(c.ID), c.MediaType, c.MediaCount)
	out := kolContent{status, c.Reason, c.Text, c.MediaType, make([]*string, len(m.Images)), make([]*string, len(m.Images)), m.Video, m.Poster, discover.Sizes(c.Sizes)}
	for n, size := range out.MediaSizes {
		if size == nil {
			out.VideoURL, out.VideoPosterURL = nil, nil // of a post with images they are nil anyway
		} else if n < len(m.Images) {
			out.ImageURLs[n], out.ImageSmallURLs[n] = &m.Images[n], &m.SmallImages[n]
		}
	}
	return out
}

// ListPosts is one of the five lists.
func (h *Handler) ListPosts(w http.ResponseWriter, r *http.Request) {
	list := r.URL.Query().Get("list")
	p, err := httpx.ParsePage(r, 2)
	if err == nil && !slices.Contains(lists, list) {
		err = httpx.InvalidArgument("list")
	}
	var after place
	if err == nil && p.Cursor != nil {
		after.At, after.ID, err = httpx.ParseTimeCursor(p.Cursor[0], p.Cursor[1])
	}
	var all []summary
	if err == nil {
		all, err = h.Store.Summaries(r.Context(), staff.ID(r))
	}
	all = slices.DeleteFunc(all, func(s summary) bool {
		return s.list() != list || p.Cursor != nil && s.place().compare(after) >= 0
	})
	slices.SortFunc(all, func(a, b summary) int { return b.place().compare(a.place()) })
	page := httpx.Cut(all, p, func(s summary) []string {
		at := s.place()
		return httpx.TimeCursor(at.At, at.ID)
	}, func(s summary) uint64 { return s.ID })
	var rows map[uint64]postRow
	if err == nil {
		rows, err = h.Store.Posts(r.Context(), staff.ID(r), page.Items...)
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := httpx.List[kolPost]{Items: []kolPost{}, NextCursor: page.NextCursor}
	for _, folderID := range page.Items {
		if row, ok := rows[folderID]; ok { // else it was deleted between the reads
			out.Items = append(out.Items, h.toKolPost(row))
		}
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// CountPosts is how many posts there are in each list, and in which of them something needs the KOL. In "rejected" all do.
func (h *Handler) CountPosts(w http.ResponseWriter, r *http.Request) {
	all, err := h.Store.Summaries(r.Context(), staff.ID(r))
	if err != nil {
		writeError(w, r, err)
		return
	}
	counts, alerts := map[string]int{}, map[string]bool{}
	for _, s := range all {
		counts[s.list()]++
		alerts[s.list()] = alerts[s.list()] || s.alert()
	}
	out := map[string]any{}
	for _, list := range lists {
		out[list] = counts[list]
		if list != "rejected" {
			out[list+"_alert"] = alerts[list]
		}
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handler) GetPost(w http.ResponseWriter, r *http.Request) {
	h.answerPost(w, r, h.Store.Post)
}

// answerPost does something with the post of the path and answers with what it is then.
func (h *Handler) answerPost(w http.ResponseWriter, r *http.Request, do func(ctx context.Context, kolID, folderID uint64) (postRow, error)) {
	folderID, ok := pathID(w, r)
	if !ok {
		return
	}
	p, err := do(r.Context(), staff.ID(r), folderID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, h.toKolPost(p))
}

// checkContent applies the contract's checks (rules 20, 21): a text post needs text; it has 0 files, one with images 1 to
// 9, one with a video 1. field is what the count came in.
func checkContent(text string, mediaType *int, count int, field string) (content, error) {
	if mediaType == nil || *mediaType < media.PostText || *mediaType > media.PostVideo {
		return content{}, httpx.InvalidArgument("media_type")
	}
	limits := map[int][2]int{media.PostText: {0, 0}, media.PostImages: {1, 9}, media.PostVideo: {1, 1}}[*mediaType]
	if count < limits[0] || count > limits[1] {
		return content{}, httpx.InvalidArgument(field)
	}
	minText := 0
	if *mediaType == media.PostText {
		minText = 1
	}
	text, err := httpx.Text(text, "text", minText, 2000)
	return content{Text: text, MediaType: *mediaType, MediaCount: count}, err
}

// postUploads issues an upload token for each file of a version that it does not keep: slot n is image n, or slot 0 the
// video. The token's max_bytes is the per-file limit.
func (h *Handler) postUploads(postID uint64, mediaType int, keep []*int) []upload {
	maxBytes := int64(maxPostImageBytes)
	if mediaType == media.PostVideo {
		maxBytes = maxPostVideoBytes
	}
	out := []upload{}
	for slot, n := range keep {
		if n == nil {
			out = append(out, h.upload(sign.KindPost, postID, slot, maxBytes))
		}
	}
	return out
}

func (h *Handler) CreatePost(w http.ResponseWriter, r *http.Request) {
	var req struct {
		FolderName string `json:"folder_name"`
		Text       string `json:"text"`
		MediaType  *int   `json:"media_type"`
		MediaCount *int   `json:"media_count"`
	}
	err := httpx.DecodeLargeJSON(w, r, &req)
	var name string
	if err == nil {
		name, err = httpx.Text(req.FolderName, "folder_name", 1, 64)
	}
	if err == nil && req.MediaCount == nil {
		err = httpx.InvalidArgument("media_count")
	}
	var c content
	if err == nil {
		c, err = checkContent(req.Text, req.MediaType, *req.MediaCount, "media_count")
	}
	var p postRow
	none := make([]*int, c.MediaCount) // nothing to keep
	if err == nil {
		c.Sizes = keptSizes(nil, none)
		p, err = h.Store.CreatePost(r.Context(), staff.ID(r), name, c, h.now())
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"post": h.toKolPost(p), "uploads": h.postUploads(p.Post.ID, c.MediaType, none)})
}

// SavePost saves a new version of a post. keep has an entry for each of its files: the place in the last version of one
// that stays, or null for one still to be uploaded.
func (h *Handler) SavePost(w http.ResponseWriter, r *http.Request) {
	folderID, ok := pathID(w, r)
	if !ok {
		return
	}
	var req struct {
		From      string `json:"from"`
		Text      string `json:"text"`
		MediaType *int   `json:"media_type"`
		Keep      []*int `json:"keep"`
	}
	err := httpx.DecodeLargeJSON(w, r, &req)
	if err == nil && req.Keep == nil {
		err = httpx.InvalidArgument("keep")
	}
	var c content
	if err == nil {
		c, err = checkContent(req.Text, req.MediaType, len(req.Keep), "keep")
	}
	var cur postRow
	if err == nil {
		cur, err = h.Store.Post(r.Context(), staff.ID(r), folderID)
	}
	if err == nil && (cur.Waits() || req.From != id(cur.saved().ID)) {
		err = review.ErrInvalidState
	}
	if err == nil && !canKeep(req.Keep, cur.saved(), c.MediaType) {
		err = httpx.InvalidArgument("keep")
	}
	var p postRow
	if err == nil {
		c.Sizes = keptSizes(cur.saved().Sizes, req.Keep)
		p, err = h.save(r.Context(), cur, c, req.Keep)
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"post": h.toKolPost(p), "uploads": h.postUploads(p.saved().ID, c.MediaType, req.Keep)})
}

// canKeep: the places kept must rise (files keep their order), and be of the same type, and their files must have arrived.
func canKeep(keep []*int, from content, mediaType int) bool {
	sizes, last := discover.Sizes(from.Sizes), -1
	for _, n := range keep {
		if n == nil {
			continue
		}
		if mediaType != from.MediaType || *n <= last || *n >= len(sizes) || sizes[*n] == nil {
			return false
		}
		last = *n
	}
	return true
}

// save makes the new version a row of its own with its own directory, because files are cached by the CDN under their
// names. The kept ones are copied there first: the old version is whole until the new one is.
func (h *Handler) save(ctx context.Context, cur postRow, c content, keep []*int) (postRow, error) {
	from := cur.saved().ID
	rowID, err := h.Store.InsertVersion(ctx, cur.KolID, c, h.now())
	if err != nil {
		return postRow{}, err
	}
	src, dst := h.Posts.Prefix(from), h.Posts.Prefix(rowID)
	files := [][2]string{}
	for i, n := range keep {
		if n == nil {
			continue
		}
		if c.MediaType == media.PostVideo {
			files = append(files, [2]string{media.PostVideoObject(src), media.PostVideoObject(dst)}, [2]string{media.PostPosterObject(src), media.PostPosterObject(dst)})
		} else {
			files = append(files, [2]string{media.PostImageObject(src, *n), media.PostImageObject(dst, i)}, [2]string{media.PostSmallImageObject(src, *n), media.PostSmallImageObject(dst, i)})
		}
	}
	for _, f := range files {
		if err = h.Posts.Bucket.Copy(ctx, f[0], f[1]); err != nil {
			break
		}
	}
	if err != nil {
		// Whoever has saved or deleted the post meanwhile has deleted its files too.
		if last, gone := h.Store.Post(ctx, cur.KolID, cur.ID); gone != nil || last.saved().ID != from {
			err = cmp.Or(gone, review.ErrInvalidState)
		}
	}
	var p postRow
	var gone uint64
	if err == nil {
		p, gone, err = h.Store.Attach(ctx, cur.KolID, cur.ID, from, rowID, keep, c.Sizes)
	}
	if err != nil {
		h.dropVersion(rowID)
		return postRow{}, err
	}
	h.Posts.Delete(gone)
	return p, nil
}

// dropVersion undoes a save that failed on the way. It does not use the request's context, whose end may be the failure.
// What it cannot do now, the daily sweep does.
func (h *Handler) dropVersion(rowID uint64) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	dropped, err := h.Store.DropVersion(ctx, rowID)
	if err != nil {
		slog.Error("drop failed version", "post_id", rowID, "err", err.Error())
	}
	if dropped {
		h.Posts.Delete(rowID)
	}
}

// SendPost sends the post in with its folder, or takes that back.
func (h *Handler) SendPost(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Sent *bool  `json:"sent"`
		From string `json:"from"`
	}
	err := httpx.DecodeJSON(w, r, &req)
	if err == nil && req.Sent == nil {
		err = httpx.InvalidArgument("sent")
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	h.answerPost(w, r, func(ctx context.Context, kolID, folderID uint64) (postRow, error) {
		return h.Store.SetSent(ctx, kolID, folderID, *req.Sent, req.From, h.now())
	})
}

func (h *Handler) DropDraft(w http.ResponseWriter, r *http.Request) {
	h.answerPost(w, r, func(ctx context.Context, kolID, folderID uint64) (postRow, error) {
		p, gone, err := h.Store.DropDraft(ctx, kolID, folderID)
		if err == nil {
			h.Posts.Delete(gone)
		}
		return p, err
	})
}

func (h *Handler) SetPostHidden(w http.ResponseWriter, r *http.Request) {
	h.setPostFlag(w, r, "hidden", h.Store.SetHidden)
}

func (h *Handler) SetPostPinned(w http.ResponseWriter, r *http.Request) {
	h.setPostFlag(w, r, "pinned", func(ctx context.Context, kolID, folderID uint64, pinned bool) (postRow, error) {
		return h.Store.SetPinned(ctx, kolID, folderID, pinned, h.Now())
	})
}

// setPostFlag reads {field: true|false}.
func (h *Handler) setPostFlag(w http.ResponseWriter, r *http.Request, field string,
	set func(ctx context.Context, kolID, folderID uint64, on bool) (postRow, error)) {
	var req map[string]any
	err := httpx.DecodeJSON(w, r, &req)
	on, ok := req[field].(bool)
	if err == nil && !ok {
		err = httpx.InvalidArgument(field)
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	h.answerPost(w, r, func(ctx context.Context, kolID, folderID uint64) (postRow, error) {
		return set(ctx, kolID, folderID, on)
	})
}

func (h *Handler) DeletePost(w http.ResponseWriter, r *http.Request) {
	folderID, ok := pathID(w, r)
	if !ok {
		return
	}
	postIDs, videoIDs, err := h.Store.DeletePost(r.Context(), staff.ID(r), folderID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	h.Posts.Delete(postIDs...)
	h.deleteObjects(videoIDs...)
	w.WriteHeader(http.StatusNoContent)
}

// HLS plays a KOL the videos of his own folders.
func (h *Handler) HLS(w http.ResponseWriter, r *http.Request) {
	h.Films.Serve(w, r, func(ctx context.Context, videoID uint64) (string, []byte, error) {
		return h.Store.Film(ctx, staff.ID(r), videoID)
	})
}
