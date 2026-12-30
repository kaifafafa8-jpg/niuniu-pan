package kol

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/sign"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/staff"
)

// Upload limits (D3) and token lifetime.
const (
	maxVideoBytes     = 4 << 30
	maxAvatarBytes    = 2 << 20
	maxPostVideoBytes = 50 << 20
	uploadTTL         = 24 * time.Hour
)

type Handler struct {
	Store *Store
	Posts *post.Store
	Now   func() time.Time
	URLs  media.StaticURLs
	// UploadURL is the transcoder's tus endpoint, https://upload.<backend>/files/.
	UploadURL string
	// UploadKey is the "upload" signing sub-key; the transcoder verifies with the same one.
	UploadKey []byte
	// FindHost is where users see the KOL's page now.
	FindHost func() string
}

func id(n uint64) string { return strconv.FormatUint(n, 10) }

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

func (h *Handler) GetMe(w http.ResponseWriter, r *http.Request) { h.answerMe(w, r, nil) }

func (h *Handler) answerMe(w http.ResponseWriter, r *http.Request, err error) {
	var p *profile
	if err == nil {
		p, err = h.Store.Profile(r.Context(), staff.ID(r))
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, kolMe{ID: id(p.ID), Account: p.Account, Name: p.Name, Bio: p.Bio,
		AvatarURL: h.URLs.Avatar(p.ID, p.AvatarKey), FansBase: p.FansBase, Fans: p.Fans, Find: "https://" + h.FindHost()})
}

func (h *Handler) PatchMe(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Name *string `json:"name"`
		Bio  *string `json:"bio"`
	}
	err := httpx.DecodeJSON(w, r, &b)
	if err == nil && b.Name != nil {
		*b.Name, err = httpx.Text(*b.Name, "name", 1, 32)
	}
	if err == nil && b.Bio != nil {
		*b.Bio, err = httpx.Text(*b.Bio, "bio", 0, 500)
	}
	if err == nil {
		err = h.Store.UpdateProfile(r.Context(), staff.ID(r), b.Name, b.Bio)
	}
	h.answerMe(w, r, err)
}

func (h *Handler) AvatarUpload(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"upload": h.Avatar(staff.ID(r))})
}

// Avatar is also for the admin office, where an admin may set it.
func (h *Handler) Avatar(kolID uint64) *upload {
	return h.upload(sign.KindAvatar, kolID, 0, maxAvatarBytes)
}

type upload struct {
	URL       string    `json:"url"`
	Token     string    `json:"token"`
	MaxBytes  int64     `json:"max_bytes"`
	ExpiresAt time.Time `json:"expires_at"`
}

// upload issues a token for one slot of a target; only versions of posts have slots other than 0.
func (h *Handler) upload(kind string, targetID uint64, slot int, maxBytes int64) *upload {
	exp := h.Now().UTC().Truncate(time.Second).Add(uploadTTL)
	tok := sign.UploadToken(h.UploadKey, sign.UploadClaims{Kind: kind, TargetID: id(targetID), Slot: slot, MaxBytes: maxBytes, Exp: exp.Unix()})
	return &upload{URL: h.UploadURL, Token: tok, MaxBytes: maxBytes, ExpiresAt: exp}
}

// uploads has an entry for each file of the version saved last: what it takes to upload it, or nil where nothing is missing.
func (h *Handler) uploads(p *post.Post) []*upload {
	v := p.W()
	maxBytes := int64(post.MaxPicture)
	if v.MediaType == media.PostVideo {
		maxBytes = maxPostVideoBytes
	}
	out := make([]*upload, len(v.Media))
	for slot, file := range v.Media {
		// As the transcoder takes them: one broken picture does not keep the others out, a broken film is over.
		if file == nil && (v.Status == post.Uploading || v.Status == post.Failed && v.MediaType == media.PostImages) {
			out[slot] = h.upload(sign.KindVersion, v.ID, slot, maxBytes)
		}
	}
	return out
}

// kolPost is a post with its folder.
type kolPost struct {
	ID          string      `json:"id"`
	Kind        post.Kind   `json:"kind"`
	Media       post.Media  `json:"media"`
	FolderName  string      `json:"folder_name"`
	CoverURL    *string     `json:"cover_url"`
	Price       *int        `json:"price"`
	Grade       *int        `json:"grade"`
	List        string      `json:"list"`
	Version     string      `json:"version"`
	Live        *kolVersion `json:"live"`
	Draft       *kolVersion `json:"draft"`
	Reason      *string     `json:"reason"`
	DownReason  *string     `json:"down_reason"`
	SentAt      *time.Time  `json:"sent_at"`
	Uploading   bool        `json:"uploading"`
	OwnFailed   bool        `json:"own_failed"`
	Processing  bool        `json:"processing"`
	Nothing     bool        `json:"nothing"`
	Hidden      bool        `json:"hidden"`
	Pinned      bool        `json:"pinned"`
	SavedAt     time.Time   `json:"saved_at"`
	PublishedAt *time.Time  `json:"published_at"`
	Videos      videoCounts `json:"videos"`
}

// kolVersion is one version of a post. Its files are null where they have not arrived.
type kolVersion struct {
	Status         int       `json:"status"`
	Text           string    `json:"text"`
	MediaType      int       `json:"media_type"`
	ImageURLs      []*string `json:"image_urls"`
	ImageSmallURLs []*string `json:"image_small_urls"`
	VideoURL       *string   `json:"video_url"`
}

type videoCounts struct {
	Uploading  int `json:"uploading"`
	Processing int `json:"processing"`
	Failed     int `json:"failed"`
	Fresh      int `json:"fresh"`
	Live       int `json:"live"`
	Refused    int `json:"refused"`
}

func (h *Handler) toPost(p *post.Post) kolPost {
	s := p.Submission()
	first := p.First()
	return kolPost{ID: id(p.ID), Kind: p.Kind, Media: p.FolderMedia, FolderName: p.FolderName, CoverURL: h.URLs.Folder(p.ID, p.FrontKey, first.ID, first.CoverKey),
		Price: p.Price, Grade: p.Grade, List: p.List(), Version: id(p.W().ID), Live: h.toVersion(p.ID, p.Live), Draft: h.toVersion(p.ID, p.Draft),
		Reason: p.Reason, DownReason: p.DownReason, SentAt: p.SentAt, Uploading: s.Uploading, OwnFailed: s.OwnFailed, Processing: s.Processing, Nothing: s.Nothing,
		Hidden: p.Hidden, Pinned: p.PinnedAt > 0, SavedAt: p.W().CreatedAt, PublishedAt: p.PublishedAt,
		Videos: videoCounts{p.Count(post.VideoUploading), p.Count(post.VideoProcessing), p.Count(post.VideoFailed),
			p.Count(post.VideoFresh), p.Count(post.VideoPassed), p.Count(post.VideoRefused)}}
}

func (h *Handler) toVersion(postID uint64, v *post.Version) *kolVersion {
	if v == nil {
		return nil
	}
	m := h.URLs.Post(postID, v.MediaType, v.Media)
	return &kolVersion{v.Status, v.Text, v.MediaType, m.Images, m.SmallImages, m.Video}
}

// ListPosts is one of the five lists, the newest first. Which list a post is in is worked out, so all posts of the KOL are
// read: he has some hundreds.
func (h *Handler) ListPosts(w http.ResponseWriter, r *http.Request) {
	list := r.URL.Query().Get("list")
	page, err := httpx.ParsePage(r, 2)
	if err == nil && !slices.Contains(post.Lists, list) {
		err = httpx.InvalidArgument("list")
	}
	var at time.Time
	var last uint64
	if err == nil && page.Cursor != nil {
		at, last, err = httpx.ParseTimeCursor(page.Cursor[0], page.Cursor[1])
	}
	var posts []*post.Post
	if err == nil {
		posts, err = post.Load(r.Context(), h.Posts.DB, `p.kol_id = ?`, staff.ID(r))
	}
	posts = slices.DeleteFunc(posts, func(p *post.Post) bool {
		return p.List() != list || page.Cursor != nil && cmp.Or(sortedBy(p).Compare(at), cmp.Compare(p.ID, last)) >= 0
	})
	slices.SortFunc(posts, func(a, b *post.Post) int { return cmp.Or(sortedBy(b).Compare(sortedBy(a)), cmp.Compare(b.ID, a.ID)) })
	httpx.Respond(w, r, http.StatusOK, httpx.Cut(posts, page, func(p *post.Post) []string { return httpx.TimeCursor(sortedBy(p), p.ID) }, h.toPost), err)
}

// sortedBy is the time that the lists go by.
func sortedBy(p *post.Post) time.Time {
	if p.PublishedAt != nil {
		return *p.PublishedAt
	}
	return p.CreatedAt
}

// CountPosts is how many posts there are in each list, and whether one of them has something for the KOL to see to.
func (h *Handler) CountPosts(w http.ResponseWriter, r *http.Request) {
	type count struct {
		Count int  `json:"count"`
		Red   bool `json:"red"`
	}
	out := map[string]*count{}
	for _, list := range post.Lists {
		out[list] = &count{}
	}
	posts, err := post.Load(r.Context(), h.Posts.DB, `p.kol_id = ?`, staff.ID(r))
	for _, p := range posts {
		c := out[p.List()]
		c.Count++
		c.Red = c.Red || p.Red()
	}
	httpx.Respond(w, r, http.StatusOK, out, err)
}

// answer does something with the post of the path, unless the request was wrong, and answers with what it is then.
func (h *Handler) answer(w http.ResponseWriter, r *http.Request, err error, do func(ctx context.Context, kolID, id uint64) (*post.Post, error)) {
	var postID uint64
	if err == nil {
		postID, err = httpx.PathID(r)
	}
	var p *post.Post
	if err == nil {
		p, err = do(r.Context(), staff.ID(r), postID)
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, h.toPost(p))
}

func (h *Handler) GetPost(w http.ResponseWriter, r *http.Request) {
	h.answer(w, r, nil, func(ctx context.Context, kolID, id uint64) (*post.Post, error) {
		return post.One(ctx, h.Posts.DB, id, kolID)
	})
}

// answerSaved is what saving answers with: the post, and what it takes to upload its files.
func (h *Handler) answerSaved(w http.ResponseWriter, r *http.Request, status int, p *post.Post, err error) {
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, status, map[string]any{"post": h.toPost(p), "uploads": h.uploads(p)})
}

// checkContent applies the contract's checks (criteria 20, 21): a text post needs text; it has 0 files, one with images 1 to
// 9, one with a video 1. field is what the count came in.
func checkContent(text string, mediaType *int, count int, field string) (string, error) {
	if mediaType == nil || *mediaType < media.PostText || *mediaType > media.PostVideo {
		return "", httpx.InvalidArgument("media_type")
	}
	limits := map[int][2]int{media.PostText: {0, 0}, media.PostImages: {1, 9}, media.PostVideo: {1, 1}}[*mediaType]
	if count < limits[0] || count > limits[1] {
		return "", httpx.InvalidArgument(field)
	}
	minText := 0
	if *mediaType == media.PostText {
		minText = 1
	}
	return httpx.Text(text, "text", minText, 2000)
}

// clientKey is how the page names what it asks for, so that asking twice makes only one.
var clientKey = regexp.MustCompile(`^[0-9a-f]{32}$`)

func checkKey(key string) error {
	if !clientKey.MatchString(key) {
		return httpx.InvalidArgument("key")
	}
	return nil
}

// newPost is what a new post is besides its content. What its kind does not have must not come at all: the page would be
// wrong about what it makes.
type newPost struct {
	Kind       string  `json:"kind"`
	Media      *string `json:"media"`
	FolderName *string `json:"folder_name"`
	Price      *int    `json:"price"`
}

func (b newPost) check() (n post.New, err error) {
	n.Kind = post.ParseKind(b.Kind)
	if n.Kind == 0 {
		return n, httpx.InvalidArgument("kind")
	}
	if n.Kind != post.Paid && b.Price != nil || n.Kind == post.Paid && b.Price == nil {
		return n, httpx.InvalidArgument("price")
	}
	if n.Kind == post.Plain {
		if b.Media != nil {
			err = httpx.InvalidArgument("media")
		} else if b.FolderName != nil {
			err = httpx.InvalidArgument("folder_name")
		}
		return n, err
	}
	if b.Media != nil {
		n.FolderMedia = post.ParseMedia(*b.Media)
	}
	if n.FolderMedia != post.OfVideos && (n.FolderMedia != post.OfPictures || n.Kind != post.Paid) {
		return n, httpx.InvalidArgument("media")
	}
	if b.FolderName == nil {
		return n, httpx.InvalidArgument("folder_name")
	}
	n.FolderName, n.Price = *b.FolderName, b.Price
	return n, checkFolder(&n.FolderName, n.Price)
}

// checkFolder checks the name and the price of a folder; nil is not there to be checked.
func checkFolder(name *string, price *int) (err error) {
	if name != nil {
		*name, err = httpx.Text(*name, "folder_name", 1, 64)
	}
	if err == nil && price != nil && (*price < 1 || *price > 9999) {
		err = httpx.InvalidArgument("price")
	}
	return err
}

func (h *Handler) CreatePost(w http.ResponseWriter, r *http.Request) {
	var b struct {
		newPost
		Key        string `json:"key"`
		Text       string `json:"text"`
		MediaType  *int   `json:"media_type"`
		MediaCount *int   `json:"media_count"`
	}
	var n post.New
	err := httpx.DecodeLargeJSON(w, r, &b)
	if err == nil {
		err = checkKey(b.Key)
	}
	if err == nil {
		n, err = b.check()
	}
	if err == nil && b.MediaCount == nil {
		err = httpx.InvalidArgument("media_count")
	}
	if err == nil {
		b.Text, err = checkContent(b.Text, b.MediaType, *b.MediaCount, "media_count")
	}
	var p *post.Post
	if err == nil {
		p, err = h.Posts.Create(r.Context(), staff.ID(r), b.Key, n, post.Content{Text: b.Text, MediaType: *b.MediaType, Media: make(media.Files, *b.MediaCount)})
	}
	h.answerSaved(w, r, http.StatusCreated, p, err)
}

// SavePost saves a new version. from and keep are about the version that the page began with.
func (h *Handler) SavePost(w http.ResponseWriter, r *http.Request) {
	var b struct {
		From      string `json:"from"`
		Text      string `json:"text"`
		MediaType *int   `json:"media_type"`
		Keep      []*int `json:"keep"`
	}
	err := httpx.DecodeLargeJSON(w, r, &b)
	if err == nil && b.Keep == nil {
		err = httpx.InvalidArgument("keep")
	}
	if err == nil {
		b.Text, err = checkContent(b.Text, b.MediaType, len(b.Keep), "keep")
	}
	var postID uint64
	if err == nil {
		postID, err = httpx.PathID(r)
	}
	var p *post.Post
	if err == nil {
		p, err = h.Posts.Save(r.Context(), staff.ID(r), postID, version(b.From), b.Text, *b.MediaType, b.Keep)
	}
	h.answerSaved(w, r, http.StatusOK, p, err)
}

// version reads what the page hands back. 0, for what is no version at all, is never the one saved last.
func version(from string) uint64 {
	n, _ := strconv.ParseUint(from, 10, 64)
	return n
}

func (h *Handler) DropDraft(w http.ResponseWriter, r *http.Request) {
	h.answer(w, r, nil, h.Posts.DropDraft)
}

func (h *Handler) SendPost(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Sent *bool  `json:"sent"`
		From string `json:"from"`
	}
	err := httpx.DecodeJSON(w, r, &b)
	if err == nil && b.Sent == nil {
		err = httpx.InvalidArgument("sent")
	}
	h.answer(w, r, err, func(ctx context.Context, kolID, id uint64) (*post.Post, error) {
		if !*b.Sent {
			return h.Posts.Cancel(ctx, kolID, id)
		}
		return h.Posts.Send(ctx, kolID, id, version(b.From))
	})
}

func (h *Handler) DeletePost(w http.ResponseWriter, r *http.Request) {
	postID, err := httpx.PathID(r)
	if err == nil {
		err = h.Posts.Delete(r.Context(), staff.ID(r), postID)
	}
	httpx.Respond(w, r, http.StatusNoContent, nil, err)
}

func (h *Handler) SetHidden(w http.ResponseWriter, r *http.Request) {
	h.set(w, r, "hidden", h.Posts.SetHidden)
}

func (h *Handler) SetPinned(w http.ResponseWriter, r *http.Request) {
	h.set(w, r, "pinned", h.Posts.SetPinned)
}

// set reads {field: true|false}.
func (h *Handler) set(w http.ResponseWriter, r *http.Request, field string, to func(ctx context.Context, kolID, id uint64, on bool) (*post.Post, error)) {
	var b map[string]any
	err := httpx.DecodeJSON(w, r, &b)
	on, ok := b[field].(bool)
	if err == nil && !ok {
		err = httpx.InvalidArgument(field)
	}
	h.answer(w, r, err, func(ctx context.Context, kolID, id uint64) (*post.Post, error) { return to(ctx, kolID, id, on) })
}

// ChangeFolder changes the name of the folder, its price, or both.
func (h *Handler) ChangeFolder(w http.ResponseWriter, r *http.Request) {
	var b struct {
		FolderName *string `json:"folder_name"`
		Price      *int    `json:"price"`
	}
	err := httpx.DecodeJSON(w, r, &b)
	if err == nil && b.FolderName == nil && b.Price == nil {
		err = httpx.InvalidArgument("body")
	}
	if err == nil {
		err = checkFolder(b.FolderName, b.Price)
	}
	h.answer(w, r, err, func(ctx context.Context, kolID, id uint64) (*post.Post, error) {
		return h.Posts.Change(ctx, kolID, id, b.FolderName, b.Price)
	})
}

// ListPaid is what the KOL puts in order for his page: the paid posts that he has not hidden.
func (h *Handler) ListPaid(w http.ResponseWriter, r *http.Request) {
	posts, err := post.Shelf(r.Context(), h.Posts.DB, staff.ID(r))
	items := []kolPost{}
	for _, p := range posts {
		items = append(items, h.toPost(p))
	}
	httpx.Respond(w, r, http.StatusOK, map[string]any{"items": items}, err)
}

func (h *Handler) SetPaidOrder(w http.ResponseWriter, r *http.Request) {
	ids, err := decodeIDs(w, r, "post_ids")
	if err == nil {
		err = h.Posts.SetShelf(r.Context(), staff.ID(r), ids)
	}
	httpx.Respond(w, r, http.StatusNoContent, nil, err)
}

// FolderCoverUpload issues a token for the cover of a folder.
func (h *Handler) FolderCoverUpload(w http.ResponseWriter, r *http.Request) {
	postID, err := httpx.PathID(r)
	var p *post.Post
	if err == nil {
		p, err = post.One(r.Context(), h.Posts.DB, postID, staff.ID(r))
	}
	if err == nil && p.Kind == post.Plain {
		err = httpx.ErrInvalidState
	}
	httpx.Respond(w, r, http.StatusOK, map[string]any{"upload": h.upload(sign.KindFront, postID, 0, post.MaxPicture)}, err)
}

type kolVideo struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	DurationSec *uint32   `json:"duration_sec"`
	CoverURL    *string   `json:"cover_url"`
	PictureURL  *string   `json:"picture_url"`
	Status      int       `json:"status"`
	SizeBytes   uint64    `json:"size_bytes"`
	CreatedAt   time.Time `json:"created_at"`
	Reason      *string   `json:"reason"`
}

func (h *Handler) toVideo(v *post.Video) kolVideo {
	return kolVideo{ID: id(v.ID), Title: v.Title, DurationSec: v.DurationSec, CoverURL: h.URLs.Cover(v.ID, v.CoverKey), PictureURL: h.URLs.Picture(v.ID, v.Picture),
		Status: v.Status, SizeBytes: v.SizeBytes, CreatedAt: v.CreatedAt, Reason: v.Reason}
}

// ListVideos lists all videos of a post, whatever their status, in the KOL's order.
func (h *Handler) ListVideos(w http.ResponseWriter, r *http.Request) {
	page, err := httpx.ParsePage(r, 2)
	var position, last uint64
	if err == nil && page.Cursor != nil {
		var err2 error
		position, err = strconv.ParseUint(page.Cursor[0], 10, 32)
		if last, err2 = strconv.ParseUint(page.Cursor[1], 10, 64); err != nil || err2 != nil {
			err = httpx.InvalidArgument("cursor")
		}
	}
	var postID uint64
	if err == nil {
		postID, err = httpx.PathID(r)
	}
	if err == nil {
		_, err = post.One(r.Context(), h.Posts.DB, postID, staff.ID(r))
	}
	var videos []*post.Video
	if err == nil {
		videos, err = post.Videos(r.Context(), h.Posts.DB, `post_id = ? AND (position > ? OR position = ? AND id > ?) ORDER BY position, id LIMIT ?`,
			postID, position, position, last, page.Limit+1)
	}
	httpx.Respond(w, r, http.StatusOK, httpx.Cut(videos, page,
		func(v *post.Video) []string { return []string{id(uint64(v.Position)), id(v.ID)} }, h.toVideo), err)
}

func (h *Handler) CreateVideo(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Key       string `json:"key"`
		Title     string `json:"title"`
		SizeBytes int64  `json:"size_bytes"`
	}
	err := httpx.DecodeJSON(w, r, &b)
	if err == nil {
		err = checkKey(b.Key)
	}
	if err == nil {
		b.Title, err = httpx.Text(b.Title, "title", 1, 128)
	}
	if err == nil && (b.SizeBytes < 1 || b.SizeBytes > maxVideoBytes) {
		err = httpx.InvalidArgument("size_bytes")
	}
	var postID uint64
	if err == nil {
		postID, err = httpx.PathID(r)
	}
	var p *post.Post
	var v *post.Video
	if err == nil {
		p, v, err = h.Posts.AddVideo(r.Context(), staff.ID(r), postID, b.Key, b.Title, uint64(b.SizeBytes))
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var up *upload
	if v.Status == post.VideoUploading {
		kind := sign.KindVideo
		if p.FolderMedia == post.OfPictures {
			kind = sign.KindPicture
		}
		up = h.upload(kind, v.ID, 0, int64(v.SizeBytes)) // exactly the declared size, so size_bytes is what the file really is
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"video": h.toVideo(v), "upload": up})
}

func (h *Handler) RenameVideo(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Title string `json:"title"`
	}
	err := httpx.DecodeJSON(w, r, &b)
	if err == nil {
		b.Title, err = httpx.Text(b.Title, "title", 1, 128)
	}
	var videoID uint64
	if err == nil {
		videoID, err = httpx.PathID(r)
	}
	var v *post.Video
	if err == nil {
		v, err = h.Posts.RenameVideo(r.Context(), staff.ID(r), videoID, b.Title)
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, h.toVideo(v))
}

func (h *Handler) DeleteVideo(w http.ResponseWriter, r *http.Request) {
	videoID, err := httpx.PathID(r)
	if err == nil {
		err = h.Posts.DeleteVideo(r.Context(), staff.ID(r), videoID)
	}
	httpx.Respond(w, r, http.StatusNoContent, nil, err)
}

// CoverUpload issues a token for one cover of a video, whatever its status but refused (rule 11). A picture is its own.
func (h *Handler) CoverUpload(w http.ResponseWriter, r *http.Request) {
	videoID, err := httpx.PathID(r)
	var p *post.Post
	var v *post.State
	if err == nil {
		p, v, err = post.OfVideo(r.Context(), h.Posts.DB, videoID, staff.ID(r))
	}
	if err == nil && (v.Status == post.VideoRefused || p.FolderMedia == post.OfPictures) {
		err = httpx.ErrInvalidState
	}
	httpx.Respond(w, r, http.StatusOK, map[string]any{"upload": h.upload(sign.KindCover, videoID, 0, post.MaxPicture)}, err)
}

// decodeIDs reads {field: [ids]}, an order (up to 32KB).
func decodeIDs(w http.ResponseWriter, r *http.Request, field string) ([]uint64, error) {
	// Raw first, so that a body that is JSON but whose field is no array of strings names the field.
	var b map[string]json.RawMessage
	err := httpx.DecodeLargeJSON(w, r, &b)
	var given []string
	if err == nil && (json.Unmarshal(b[field], &given) != nil || given == nil) {
		err = httpx.InvalidArgument(field)
	}
	ids := make([]uint64, len(given))
	for i, s := range given {
		var wrong error
		if ids[i], wrong = strconv.ParseUint(s, 10, 64); wrong != nil {
			err = httpx.InvalidArgument(field)
		}
	}
	return ids, err
}

// SetVideoOrder takes the order of all videos of a post at once.
func (h *Handler) SetVideoOrder(w http.ResponseWriter, r *http.Request) {
	ids, err := decodeIDs(w, r, "video_ids")
	var postID uint64
	if err == nil {
		postID, err = httpx.PathID(r)
	}
	if err == nil {
		err = h.Posts.SetVideoOrder(r.Context(), staff.ID(r), postID, ids)
	}
	httpx.Respond(w, r, http.StatusNoContent, nil, err)
}
