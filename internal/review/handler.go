package review

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/discover"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/drive"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/sign"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/staff"
)

type Handler struct {
	Store *Store
	Now   func() time.Time
	URLs  media.StaticURLs
	Posts PostFiles
	// VideoHost, VideoAuthKey and ContentKey are for playing the videos of a folder.
	VideoHost    func() string
	VideoAuthKey string
	ContentKey   []byte
	// FindHost is the discover domain in use, which the page with the live posts shows in a frame.
	FindHost func() string

	mu    sync.Mutex
	desks map[string]desk // by folder
}

// desk is who has a folder on his screen, and when he said so last. The queue is in the same order for everybody, so
// without this two reviewers would look at the same item all the time. It is a hint and no lock: the version is what keeps
// a second verdict out, so it lives in memory only. When two name the same folder it stays with the first: the page of the
// second goes on to the next one, and if each were told of the other, both would.
type desk struct {
	staffID uint64
	name    string
	at      time.Time
}

const deskTTL = 30 * time.Second

// sit notes what a reviewer looks at and returns what the others do, by folder.
func (h *Handler) sit(staffID uint64, name, at string) map[string]string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.desks == nil {
		h.desks = map[string]desk{}
	}
	now := h.Now()
	others := map[string]string{}
	for folder, d := range h.desks {
		switch {
		case now.Sub(d.at) > deskTTL || d.staffID == staffID && at != "":
			delete(h.desks, folder)
		case d.staffID != staffID:
			others[folder] = d.name
		}
	}
	if at != "" { // a second tab without a desk says nothing, and takes nothing back
		for folder := range strings.SplitSeq(at, ",") {
			if others[folder] == "" {
				h.desks[folder] = desk{staffID, name, now}
			}
		}
	}
	return others
}

// PostFiles are the media of posts in the static bucket.
type PostFiles struct {
	Bucket media.Bucket
	DirKey []byte
}

func (p PostFiles) Prefix(id uint64) string { return media.PostPrefix(id, sign.PostDir(p.DirKey, id)) }

// Delete removes the media of posts rows that are gone, after the commit and off the request (data rule 4); id 0 is
// skipped. A failure is only logged: the daily sweep removes what is left.
func (p PostFiles) Delete(ids ...uint64) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		for _, id := range ids {
			if id == 0 {
				continue
			}
			if err := media.DeletePrefix(ctx, p.Bucket, p.Prefix(id)); err != nil {
				slog.Error("delete post objects (the daily sweep retries)", "post_id", id, "err", err.Error())
			}
		}
	}()
}

func (h *Handler) now() time.Time { return h.Now().UTC().Truncate(time.Second) }

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		err = httpx.ErrNotFound
	case errors.Is(err, ErrInvalidState):
		err = httpx.ErrInvalidState
	}
	httpx.WriteError(w, r, err)
}

// answer is 204, or the error.
func answer(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func id(n uint64) string { return strconv.FormatUint(n, 10) }

// pathID: an id that does not parse names nothing.
func pathID(r *http.Request) (uint64, error) {
	n, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, ErrNotFound
	}
	return n, nil
}

func (h *Handler) Queue(w http.ResponseWriter, r *http.Request) {
	name, top, err := h.Store.Desk(r.Context(), staff.ID(r), h.now())
	var folders []*folder
	if err == nil {
		folders, err = h.Store.Queue(r.Context())
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	type waiting struct {
		ID      string  `json:"id"`
		Version string  `json:"version"`
		By      *string `json:"by"`
	}
	items := []waiting{}
	others := h.sit(staff.ID(r), name, r.URL.Query().Get("at"))
	for _, f := range folders {
		item := waiting{ID: id(f.ID), Version: f.version()}
		if by, ok := others[item.ID]; ok {
			item.By = &by
		}
		items = append(items, item)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"name": name, "items": items, "top": top, "find": "https://" + h.FindHost()})
}

type item struct {
	ID           string            `json:"id"`
	Version      string            `json:"version"`
	Kind         *string           `json:"kind"`
	Status       *int              `json:"status"`
	Kol          discover.KolBrief `json:"kol"`
	WaitingSince *time.Time        `json:"waiting_since"`
	PublishAt    *time.Time        `json:"publish_at"`
	Live         *live             `json:"live"`
	Hidden       *string           `json:"hidden"`
	Saves        int               `json:"saves"`
	Rejected     *rejected         `json:"rejected"`
	Again        bool              `json:"again"`
	Text         *string           `json:"text"`
	TextBefore   *string           `json:"text_before"`
	Pictures     []picture         `json:"pictures"`
	PicturesGone int               `json:"pictures_gone"`
	Film         *film             `json:"film"`
	Folder       string            `json:"folder"`
	Videos       []itemVideo       `json:"videos"`
	VideosGone   []string          `json:"videos_gone"`
}

type live struct {
	PublishedAt *time.Time `json:"published_at"`
	Grade       *int       `json:"grade"`
}

type rejected struct {
	Reason *string   `json:"reason"`
	At     time.Time `json:"at"`
	By     string    `json:"by"`
}

type picture struct {
	SmallURL string  `json:"small_url"`
	URL      string  `json:"url"`
	Change   *string `json:"change"`
}

type film struct {
	URL       string  `json:"url"`
	PosterURL *string `json:"poster_url"`
	Change    *string `json:"change"`
}

type itemVideo struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	DurationSec *uint32 `json:"duration_sec"`
	CoverURL    *string `json:"cover_url"`
	Change      *string `json:"change"`
	Reason      *string `json:"reason"`
}

// QueueItem is Folder for one that is in the queue.
func (h *Handler) QueueItem(w http.ResponseWriter, r *http.Request) { h.folder(w, r, true) }
func (h *Handler) Folder(w http.ResponseWriter, r *http.Request)    { h.folder(w, r, false) }

func (h *Handler) folder(w http.ResponseWriter, r *http.Request, queued bool) {
	folderID, err := pathID(r)
	var f *folder
	var last, latest *verdict
	if err == nil {
		f, last, latest, err = h.Store.Folder(r.Context(), folderID)
	}
	if err == nil && queued {
		if _, ok := f.queued(); !ok {
			err = ErrNotFound
		}
	}
	var saves int
	var first *time.Time
	if err == nil {
		saves, first, err = h.Store.Facts(r.Context(), folderID)
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, h.item(f, last, latest, saves, first))
}

// change says whether something was there the last time the folder was judged; nil when there was no last time.
func change(last *verdict, seen bool) *string {
	word := "new"
	if seen {
		word = "same"
	}
	if last == nil {
		return nil
	}
	return &word
}

func (h *Handler) item(f *folder, last, latest *verdict, saves int, first *time.Time) item {
	out := item{ID: id(f.ID), Version: f.version(), Kol: discover.Brief(h.URLs, f.KolID, f.KolName, f.AvatarKey), Saves: saves, Folder: f.Name, Again: f.refused(latest) != nil,
		Pictures: []picture{}, Videos: []itemVideo{}, VideosGone: []string{}}
	since, waits := f.waiting()
	if waits {
		kind := kinds[f.kind(latest)]
		out.Kind, out.WaitingSince = &kind, &since
	}
	if latest != nil && latest.Grade == 0 {
		out.Rejected = &rejected{Reason: latest.Reason, At: latest.CreatedAt, By: latest.By}
	}
	if j := f.subject(); j != nil {
		out.Text = &j.Text
		hashes := j.hashes()
		if last != nil {
			if last.Text != j.Text {
				out.TextBefore = &last.Text
			}
			for _, hash := range last.Media {
				if !slices.Contains(hashes, hash) {
					out.PicturesGone++
				}
			}
		}
		m := h.URLs.Post(f.KolID, h.Posts.Prefix(j.ID), j.MediaType, j.MediaCount)
		same := func(n int) *string { return change(last, last != nil && slices.Contains(last.Media, hashes[n])) }
		for n := range m.Images {
			out.Pictures = append(out.Pictures, picture{m.SmallImages[n], m.Images[n], same(n)})
		}
		if m.Video != nil {
			out.Film = &film{*m.Video, m.Poster, same(0)}
		}
	}
	if f.Post != nil {
		out.Status = &f.Post.Status
	}
	switch {
	case f.Post.online():
		out.Live = &live{f.Post.PublishedAt, f.Post.Grade}
		hidden := map[int]string{discover.StatusHidden: "kol", discover.StatusStopped: "stopped"}[f.Post.Status]
		if hidden != "" {
			out.Hidden = &hidden
		}
	case f.Post != nil && (waits || last != nil):
		// What SetPublishedAt will say once all of it has passed.
		at := since
		if first != nil {
			at = *first
		} else if !waits {
			at = last.SentAt
		}
		for _, v := range f.Videos {
			if v.Status != videoRefused && v.CreatedAt.After(at) {
				at = v.CreatedAt
			}
		}
		out.PublishAt = &at
	}
	for _, v := range f.Videos {
		out.Videos = append(out.Videos, itemVideo{id(v.ID), v.Title, v.DurationSec, h.URLs.Cover(v.ID, v.CoverKey), change(last, last.saw(v.ID)), v.Reason})
	}
	if last != nil {
		for _, s := range last.Videos {
			if !slices.ContainsFunc(f.Videos, func(v video) bool { return v.ID == s.ID }) {
				out.VideosGone = append(out.VideosGone, s.Title)
			}
		}
	}
	return out
}

type verdictBody struct {
	Version string             `json:"version"`
	Grade   *int               `json:"grade"`
	Reason  string             `json:"reason"`
	Videos  map[string]*string `json:"videos"`
}

// reason is the words a KOL reads, on one line of his page.
func reason(s string) (*string, error) {
	s, err := httpx.Text(s, "reason", 1, 50)
	return &s, err
}

// read takes the verdict out of the request; why is nil when it passes.
func (b *verdictBody) read(w http.ResponseWriter, r *http.Request) (grade int, why *string, err error) {
	if err := httpx.DecodeLargeJSON(w, r, b); err != nil {
		return 0, nil, err
	}
	if b.Grade == nil || *b.Grade < 0 || *b.Grade > 4 {
		return 0, nil, httpx.InvalidArgument("grade")
	}
	if *b.Grade == 0 {
		why, err = reason(b.Reason)
	}
	return *b.Grade, why, err
}

func (h *Handler) Judge(w http.ResponseWriter, r *http.Request) {
	var b verdictBody
	grade, why, err := b.read(w, r)
	marks := map[uint64]*string{}
	for key, words := range b.Videos {
		n, e := strconv.ParseUint(key, 10, 64)
		if e != nil {
			err = httpx.InvalidArgument("videos")
		} else if words != nil && err == nil {
			words, err = reason(*words)
		}
		marks[n] = words
	}
	var folderID, replaced uint64
	if err == nil {
		folderID, err = pathID(r)
	}
	if err == nil {
		replaced, err = h.Store.Judge(r.Context(), folderID, b.Version, grade, why, marks, staff.ID(r), h.now())
	}
	if err == nil {
		h.Posts.Delete(replaced)
	}
	answer(w, r, err)
}

func (h *Handler) Change(w http.ResponseWriter, r *http.Request) {
	var b verdictBody
	grade, why, err := b.read(w, r)
	var folderID uint64
	if err == nil {
		folderID, err = pathID(r)
	}
	if err == nil {
		err = h.Store.Change(r.Context(), folderID, b.Version, grade, why, staff.ID(r), h.now())
	}
	answer(w, r, err)
}

func (h *Handler) Again(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Version string `json:"version"`
	}
	err := httpx.DecodeJSON(w, r, &b)
	var folderID uint64
	if err == nil {
		folderID, err = pathID(r)
	}
	if err == nil {
		err = h.Store.Again(r.Context(), folderID, b.Version, staff.ID(r), h.now())
	}
	answer(w, r, err)
}

func (h *Handler) JudgeVideo(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Reason *string `json:"reason"`
	}
	err := httpx.DecodeJSON(w, r, &b)
	if err == nil && b.Reason != nil {
		b.Reason, err = reason(*b.Reason)
	}
	var videoID uint64
	if err == nil {
		videoID, err = pathID(r)
	}
	if err == nil {
		err = h.Store.SetVideo(r.Context(), videoID, b.Reason, staff.ID(r), h.now())
	}
	answer(w, r, err)
}

type livePost struct {
	ID          string    `json:"id"`
	Kol         string    `json:"kol"`
	Text        string    `json:"text"`
	Folder      string    `json:"folder"`
	PublishedAt time.Time `json:"published_at"`
	Grade       int       `json:"grade"`
	Saves       int       `json:"saves"`
}

func (h *Handler) Live(w http.ResponseWriter, r *http.Request) {
	p, err := httpx.ParsePage(r, 2)
	var after *liveRow
	if err == nil && p.Cursor != nil {
		after = &liveRow{}
		after.RankAt, after.PostID, err = httpx.ParseTimeCursor(p.Cursor[0], p.Cursor[1])
	}
	var rows []liveRow
	if err == nil {
		rows, err = h.Store.Live(r.Context(), after, p.Limit+1)
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, httpx.Cut(rows, p,
		func(l liveRow) []string { return httpx.TimeCursor(l.RankAt, l.PostID) },
		func(l liveRow) livePost {
			return livePost{id(l.FolderID), l.Kol, l.Text, l.Folder, l.PublishedAt, l.Grade, l.Saves}
		}))
}

type pastVerdict struct {
	ID       string    `json:"id"`
	FolderID *string   `json:"folder_id"`
	At       time.Time `json:"at"`
	By       string    `json:"by"`
	Kol      string    `json:"kol"`
	Text     string    `json:"text"`
	Folder   *string   `json:"folder"`
	Kind     string    `json:"kind"`
	Grade    int       `json:"grade"`
	Reason   *string   `json:"reason"`
}

func (h *Handler) History(w http.ResponseWriter, r *http.Request) {
	p, before, err := httpx.IDPage(r)
	var grade *int
	if q := r.URL.Query(); err == nil && q.Has("grade") {
		n, e := strconv.Atoi(q.Get("grade"))
		if grade = &n; e != nil || n < 0 || n > 4 {
			err = httpx.InvalidArgument("grade")
		}
	}
	var rows []historyRow
	if err == nil {
		rows, err = h.Store.History(r.Context(), strings.TrimSpace(r.URL.Query().Get("q")), grade, before, p.Limit+1)
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, httpx.Cut(rows, p, func(v historyRow) []string { return []string{id(v.ID)} }, func(v historyRow) pastVerdict {
		out := pastVerdict{ID: id(v.ID), At: v.At, By: v.By, Kol: v.Kol, Text: v.Text, Folder: v.Folder, Kind: kinds[v.Kind], Grade: v.Grade, Reason: v.Reason}
		if v.FolderID != nil {
			s := id(*v.FolderID)
			out.FolderID = &s
		}
		return out
	}))
}

// HLS plays a video of a folder to a reviewer, who has neither saved it nor a membership. The token is in the header, so
// neither address needs a signature.
func (h *Handler) HLS(w http.ResponseWriter, r *http.Request) {
	name, isList := strings.CutSuffix(r.PathValue("name"), ".m3u8")
	name, isKey := strings.CutSuffix(name, ".key")
	videoID, err := strconv.ParseUint(name, 10, 64)
	if err != nil || isList == isKey {
		httpx.WriteError(w, r, httpx.ErrNotFound)
		return
	}
	playlist, key, err := h.Store.Film(r.Context(), videoID)
	contentType, body := "application/octet-stream", []byte(nil)
	if err == nil && isKey {
		body, err = media.OpenContentKey(h.ContentKey, videoID, key)
	} else if err == nil {
		host, exp := h.VideoHost(), h.now().Add(drive.PlayTTL)
		playlist, err = drive.RewritePlaylist(playlist, "https://"+r.Host+"/api/v1/review/hls/"+id(videoID)+".key", func(n int) string {
			return media.SegmentURL(host, h.VideoAuthKey, videoID, n, exp)
		})
		contentType, body = "application/vnd.apple.mpegurl", []byte(playlist)
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Write(body)
}
