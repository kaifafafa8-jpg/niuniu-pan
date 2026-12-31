package review

import (
	"encoding/hex"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/discover"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/staff"
)

type Handler struct {
	Store *Store
	Posts *post.Store
	Feed  *discover.Store
	Now   func() time.Time
	URLs  media.StaticURLs
	// FindHost is the discover domain in use, which the page with the live posts shows in a frame.
	FindHost func() string

	mu    sync.Mutex
	desks map[string]desk // by post
}

// desk is who has a post on his screen, and when he said so last. The queue is in the same order for everybody, so without
// this two reviewers would look at the same item all the time. It is a hint and no lock: the stamp is what keeps a second
// verdict out, so it lives in memory only. When two name the same post it stays with the first: the page of the second goes
// on to the next one, and if each were told of the other, both would.
type desk struct {
	staffID uint64
	name    string
	at      time.Time
}

const deskTTL = 30 * time.Second

// sit notes what a reviewer looks at and returns what the others do, by post.
func (h *Handler) sit(staffID uint64, name, at string) map[string]string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.desks == nil {
		h.desks = map[string]desk{}
	}
	now := h.Now()
	others := map[string]string{}
	for id, d := range h.desks {
		switch {
		case now.Sub(d.at) > deskTTL || d.staffID == staffID && at != "":
			delete(h.desks, id)
		case d.staffID != staffID:
			others[id] = d.name
		}
	}
	if at != "" { // a second tab without a desk says nothing, and takes nothing back
		for id := range strings.SplitSeq(at, ",") {
			if others[id] == "" {
				h.desks[id] = desk{staffID, name, now}
			}
		}
	}
	return others
}

func id(n uint64) string { return strconv.FormatUint(n, 10) }

func (h *Handler) Queue(w http.ResponseWriter, r *http.Request) {
	name, today, err := h.Store.Desk(r.Context(), staff.ID(r), h.Now())
	var posts []*post.Post
	if err == nil {
		posts, err = h.Store.Queue(r.Context())
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	type waiting struct {
		ID    string  `json:"id"`
		Stamp string  `json:"stamp"`
		By    *string `json:"by"`
	}
	items := []waiting{}
	others := h.sit(staff.ID(r), name, r.URL.Query().Get("at"))
	for _, p := range posts {
		item := waiting{ID: id(p.ID), Stamp: stamp(p)}
		if by, ok := others[item.ID]; ok {
			item.By = &by
		}
		items = append(items, item)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"name": name, "items": items, "today": today, "find": "https://" + h.FindHost()})
}

// stamp is of a post that waits.
func stamp(p *post.Post) string { return hex.EncodeToString(p.Stamp(*p.SentAt)) }

// item is a post as a reviewer sees it. Everything from Stamp on is only of one that he is to judge, but for Refusal.
type item struct {
	ID           string            `json:"id"`
	Kind         post.Kind         `json:"kind"`
	Media        post.Media        `json:"media"`
	Price        *int              `json:"price"`
	Kol          discover.KolBrief `json:"kol"`
	Folder       string            `json:"folder"`
	CoverURL     *string           `json:"cover_url"`
	Day          *Day              `json:"day"`
	Online       bool              `json:"online"`
	Grade        *int              `json:"grade"`
	PublishedAt  *time.Time        `json:"published_at"`
	DownReason   *string           `json:"down_reason"`
	Hidden       *string           `json:"hidden"`
	Saves        int               `json:"saves"`
	WaitingSince *time.Time        `json:"waiting_since"`
	Text         string            `json:"text"`
	Pictures     []picture         `json:"pictures"`
	Film         *film             `json:"film"`
	Videos       []video           `json:"videos"`
	Stamp        *string           `json:"stamp"`
	Label        *string           `json:"label"`
	Rejected     *rejected         `json:"rejected"`
	TextBefore   *string           `json:"text_before"`
	PicturesGone int               `json:"pictures_gone"`
	FilmsGone    int               `json:"films_gone"`
	VideosGone   []string          `json:"videos_gone"`
	Refusal      *refusal          `json:"refusal"`
}

type rejected struct {
	Reason *string   `json:"reason"`
	At     time.Time `json:"at"`
	By     string    `json:"by"`
}

type refusal struct {
	ID string `json:"id"`
	rejected
	Undo string `json:"undo"`
}

type picture struct {
	SmallURL *string `json:"small_url"`
	URL      *string `json:"url"`
	Change   *string `json:"change"`
}

type film struct {
	URL       string  `json:"url"`
	PosterURL *string `json:"poster_url"`
	Change    *string `json:"change"`
}

type video struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	Status      int     `json:"status"`
	DurationSec *uint32 `json:"duration_sec"`
	CoverURL    *string `json:"cover_url"`
	PictureURL  *string `json:"picture_url"`
	Change      *string `json:"change"`
	Reason      *string `json:"reason"`
}

// QueueItem is a post in the queue, with what the KOL saved last and what is new in it.
func (h *Handler) QueueItem(w http.ResponseWriter, r *http.Request) {
	h.see(w, r, func(s *seen) (item, error) {
		if !s.CanJudge() {
			return item{}, httpx.ErrNotFound
		}
		out := h.item(s, s.W(), s.last)
		word, label := stamp(s.Post), "new"
		out.Stamp, out.Label = &word, &label
		if s.Live != nil {
			label = "change"
		} else if s.last != nil {
			label = "again"
		}
		if s.last == nil {
			return out, nil
		}
		if s.last.Grade == 0 {
			out.Rejected = &rejected{s.last.Reason, s.last.CreatedAt, s.last.By}
		}
		if s.last.Text != out.Text {
			out.TextBefore = &s.last.Text
		}
		gone := &out.PicturesGone
		if s.last.MediaType == media.PostVideo {
			gone = &out.FilmsGone
		}
		for _, key := range s.last.Media {
			if !slices.Contains(s.W().Media.Keys(), key) {
				*gone++
			}
		}
		for _, was := range s.last.Videos {
			if !slices.ContainsFunc(s.videos, func(v *post.Video) bool { return v.ID == was.ID }) {
				out.VideosGone = append(out.VideosGone, was.Title)
			}
		}
		return out, nil
	})
}

// Post is any post, with what users see of it.
func (h *Handler) Post(w http.ResponseWriter, r *http.Request) {
	h.see(w, r, func(s *seen) (item, error) {
		v := s.Live
		if v == nil {
			v = s.Draft
		}
		out := h.item(s, v, nil)
		if last := s.latest; last != nil && last.Grade == 0 {
			out.Refusal = &refusal{id(last.ID), rejected{last.Reason, last.CreatedAt, last.By}, s.Undo(last)}
		}
		return out, nil
	})
}

func (h *Handler) see(w http.ResponseWriter, r *http.Request, show func(*seen) (item, error)) {
	postID, err := httpx.PathID(r)
	var s *seen
	if err == nil {
		s, err = h.Store.See(r.Context(), postID)
	}
	var out item
	if err == nil {
		out, err = show(s)
	}
	httpx.Respond(w, r, http.StatusOK, out, err)
}

// item is version v of the post, with what is new in it since last, which is nil when there is nothing to compare it to.
func (h *Handler) item(s *seen, v *post.Version, last *post.Verdict) item {
	first := s.First()
	out := item{ID: id(s.ID), Kind: s.Kind, Media: s.FolderMedia, Price: s.Price, Kol: discover.Brief(h.URLs, s.KolID, s.KolName, s.AvatarKey), Folder: s.FolderName,
		CoverURL: h.URLs.Folder(s.ID, s.FrontKey, first.ID, first.CoverKey), Day: s.day, Online: s.Online(), Grade: s.Grade,
		PublishedAt: s.PublishedAt, DownReason: s.DownReason, Saves: s.saves, WaitingSince: s.SentAt, Text: v.Text, Pictures: []picture{}, Videos: []video{}, VideosGone: []string{}}
	switch kol, stopped := "kol", "stopped"; {
	case s.Hidden:
		out.Hidden = &kol
	case s.HidePosts:
		out.Hidden = &stopped
	}
	change := func(was func(*post.Verdict) bool) *string {
		word := "new"
		if last == nil {
			return nil
		}
		if was(last) {
			word = "same"
		}
		return &word
	}
	m := h.URLs.Post(s.ID, v.MediaType, v.Media)
	file := func(n int) *string {
		return change(func(last *post.Verdict) bool { return v.Media[n] != nil && slices.Contains(last.Media, v.Media[n].Key) })
	}
	for n := range m.Images {
		out.Pictures = append(out.Pictures, picture{m.SmallImages[n], m.Images[n], file(n)})
	}
	if m.Video != nil {
		out.Film = &film{*m.Video, m.Poster, file(0)}
	}
	for _, v := range s.videos {
		out.Videos = append(out.Videos, video{id(v.ID), v.Title, v.Status, v.DurationSec, h.URLs.Cover(v.ID, v.CoverKey), h.URLs.Picture(v.ID, v.Picture), change(func(last *post.Verdict) bool {
			return slices.ContainsFunc(last.Videos, func(was post.Seen) bool { return was.ID == v.ID })
		}), v.Reason})
	}
	return out
}

// reason is the words a KOL reads, on one line of his page.
func reason(s string) (string, error) { return httpx.Text(s, "reason", 1, 50) }

func (h *Handler) Judge(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Stamp  string            `json:"stamp"`
		Grade  *int              `json:"grade"`
		Reason string            `json:"reason"`
		Videos map[string]string `json:"videos"`
	}
	err := httpx.DecodeLargeJSON(w, r, &b)
	if err == nil && (b.Grade == nil || *b.Grade < 0 || *b.Grade > 3) {
		err = httpx.InvalidArgument("grade")
	}
	var why *string
	if err == nil && *b.Grade == 0 {
		b.Reason, err = reason(b.Reason)
		why = &b.Reason
	}
	marks := map[uint64]string{}
	for key, words := range b.Videos {
		videoID, wrong := strconv.ParseUint(key, 10, 64)
		if err == nil && wrong != nil {
			err = httpx.InvalidArgument("videos")
		}
		if err == nil {
			marks[videoID], err = reason(words)
		}
	}
	var postID uint64
	if err == nil {
		postID, err = httpx.PathID(r)
	}
	if err == nil {
		given, _ := hex.DecodeString(b.Stamp) // what is no stamp is never the right one
		err = h.Posts.Judge(r.Context(), staff.ID(r), postID, given, *b.Grade, why, marks)
	}
	httpx.Respond(w, r, http.StatusNoContent, nil, err)
}

func (h *Handler) Regrade(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Grade int `json:"grade"`
	}
	err := httpx.DecodeJSON(w, r, &b)
	if err == nil && (b.Grade < 1 || b.Grade > 3) {
		err = httpx.InvalidArgument("grade")
	}
	var postID uint64
	if err == nil {
		postID, err = httpx.PathID(r)
	}
	if err == nil {
		err = h.Posts.Regrade(r.Context(), staff.ID(r), postID, b.Grade)
	}
	httpx.Respond(w, r, http.StatusNoContent, nil, err)
}

// SetDown takes a post offline for a reason, or, with null for one, puts it back.
func (h *Handler) SetDown(w http.ResponseWriter, r *http.Request) {
	postID, why, err := h.readReason(w, r)
	switch {
	case err != nil:
	case why != nil:
		err = h.Posts.TakeDown(r.Context(), staff.ID(r), postID, *why)
	default:
		err = h.Posts.PutBack(r.Context(), staff.ID(r), postID)
	}
	httpx.Respond(w, r, http.StatusNoContent, nil, err)
}

// JudgeVideo refuses a video for a reason, or, with null for one, lets it through.
func (h *Handler) JudgeVideo(w http.ResponseWriter, r *http.Request) {
	videoID, why, err := h.readReason(w, r)
	if err == nil {
		err = h.Posts.JudgeVideo(r.Context(), staff.ID(r), videoID, why)
	}
	httpx.Respond(w, r, http.StatusNoContent, nil, err)
}

func (h *Handler) readReason(w http.ResponseWriter, r *http.Request) (id uint64, why *string, err error) {
	var b struct {
		Reason *string `json:"reason"`
	}
	err = httpx.DecodeJSON(w, r, &b)
	if err == nil && b.Reason != nil {
		*b.Reason, err = reason(*b.Reason)
	}
	if err == nil {
		id, err = httpx.PathID(r)
	}
	return id, b.Reason, err
}

func (h *Handler) Undo(w http.ResponseWriter, r *http.Request) {
	verdictID, err := httpx.PathID(r)
	if err == nil {
		err = h.Posts.Undo(r.Context(), staff.ID(r), verdictID)
	}
	httpx.Respond(w, r, http.StatusNoContent, nil, err)
}

type livePost struct {
	ID          string    `json:"id"`
	Kind        post.Kind `json:"kind"`
	Price       *int      `json:"price"`
	Kol         string    `json:"kol"`
	Text        string    `json:"text"`
	Folder      string    `json:"folder"`
	PublishedAt time.Time `json:"published_at"`
	Grade       int       `json:"grade"`
	Saves       int       `json:"saves"`
}

// Live is the feed that users get, with the grades.
func (h *Handler) Live(w http.ResponseWriter, r *http.Request) {
	page, err := httpx.ParsePage(r, 2)
	var after *discover.Cursor
	if err == nil && page.Cursor != nil {
		after = &discover.Cursor{}
		after.At, after.ID, err = httpx.ParseTimeCursor(page.Cursor[0], page.Cursor[1])
	}
	var rows []discover.FeedRow
	if err == nil {
		rows, err = h.Feed.Feed(r.Context(), 0, 0, after, page.Limit+1)
	}
	var ids []uint64
	for _, p := range rows {
		ids = append(ids, p.ID)
	}
	var saves map[uint64]int
	if err == nil {
		saves, err = Saves(r.Context(), h.Store.DB, ids)
	}
	httpx.Respond(w, r, http.StatusOK, httpx.Cut(rows, page,
		func(p discover.FeedRow) []string { return httpx.TimeCursor(*p.RankAt, p.ID) },
		func(p discover.FeedRow) livePost {
			return livePost{id(p.ID), p.Kind, p.Price, p.KolName, p.Text, p.FolderName, p.PublishedAt, p.Grade, saves[p.ID]}
		}), err)
}

type pastVerdict struct {
	ID     string    `json:"id"`
	PostID *string   `json:"post_id"`
	Kind   post.Kind `json:"kind"`
	At     time.Time `json:"at"`
	By     string    `json:"by"`
	Kol    string    `json:"kol"`
	Text   string    `json:"text"`
	Folder *string   `json:"folder"`
	Action int       `json:"action"`
	Label  *string   `json:"label"`
	Video  *string   `json:"video"`
	Grade  *int      `json:"grade"`
	Reason *string   `json:"reason"`
	Undone *undone   `json:"undone"`
}

type undone struct {
	At time.Time `json:"at"`
	By string    `json:"by"`
}

func (h *Handler) History(w http.ResponseWriter, r *http.Request) {
	page, before, err := httpx.IDPage(r)
	var grade *int
	if q := r.URL.Query(); err == nil && q.Has("grade") {
		n, wrong := strconv.Atoi(q.Get("grade"))
		if grade = &n; wrong != nil || n < 0 || n > 3 {
			err = httpx.InvalidArgument("grade")
		}
	}
	var rows []*historyRow
	if err == nil {
		rows, err = h.Store.History(r.Context(), strings.TrimSpace(r.URL.Query().Get("q")), grade, before, page.Limit+1)
	}
	httpx.Respond(w, r, http.StatusOK, httpx.Cut(rows, page, func(v *historyRow) []string { return []string{id(v.ID)} }, func(v *historyRow) pastVerdict {
		out := pastVerdict{ID: id(v.ID), Kind: v.Kind, At: v.At, By: v.By, Kol: v.Kol, Text: v.Text, Folder: v.Folder, Action: v.Action, Label: v.Label, Video: v.Video, Grade: v.Grade, Reason: v.Reason}
		if v.PostID != nil {
			postID := id(*v.PostID)
			out.PostID = &postID
		}
		if v.UndoneAt != nil {
			out.Undone = &undone{*v.UndoneAt, *v.UndoneBy}
		}
		return out
	}), err)
}
