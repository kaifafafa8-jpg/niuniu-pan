package post

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/staff"
)

type Store struct {
	DB  *sql.DB
	Now func() time.Time
	// Films holds the paid videos, Static the files of posts and the covers of videos. A write deletes from them what it
	// leaves without a row.
	Films, Static media.Bucket
}

// Queryer is a database or a transaction.
type Queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// Load reads posts, each with all that the rules need, in one statement. where goes on with the order, if there is one.
func Load(ctx context.Context, q Queryer, where string, args ...any) ([]*Post, error) {
	return Each(ctx, q, `SELECT p.id, p.kol_id, k.name, k.avatar_key, k.stopped, k.hide_posts, p.kind, p.folder_media, p.folder_name, p.price, p.front_key, p.sent_at, p.reason, p.down_reason, p.hidden,
			p.grade, p.published_at, p.pinned_at, p.created_at,
			(SELECT JSON_ARRAYAGG(JSON_ARRAY(v.id, v.status, v.ready_at IS NOT NULL, v.position, v.cover_key)) FROM videos v WHERE v.post_id = p.id),
			l.id, l.status, l.text, l.media_type, l.media, l.created_at, d.id, d.status, d.text, d.media_type, d.media, d.created_at
		FROM posts p JOIN kols k ON k.id = p.kol_id LEFT JOIN versions l ON l.id = p.live_id LEFT JOIN versions d ON d.id = p.draft_id
		WHERE `+where, args, func(rows *sql.Rows, p *Post) error {
		var live, draft nullVersion
		fields := []any{&p.ID, &p.KolID, &p.KolName, &p.AvatarKey, &p.Stopped, &p.HidePosts, &p.Kind, &p.FolderMedia, &p.FolderName, &p.Price, &p.FrontKey, &p.SentAt, &p.Reason, &p.DownReason,
			&p.Hidden, &p.Grade, &p.PublishedAt, &p.PinnedAt, &p.CreatedAt, JSON{&p.Videos}}
		err := rows.Scan(append(append(fields, live.fields()...), draft.fields()...)...)
		p.Live, p.Draft = live.version(), draft.version()
		slices.SortFunc(p.Videos, func(a, b State) int { return cmp.Or(cmp.Compare(a.Position, b.Position), cmp.Compare(a.ID, b.ID)) })
		return err
	})
}

// nullVersion is a row of versions that may be missing.
type nullVersion struct {
	id                sql.Null[uint64]
	status, mediaType sql.Null[int]
	text              sql.Null[string]
	media             media.Files
	createdAt         sql.NullTime
}

func (n *nullVersion) fields() []any {
	return []any{&n.id, &n.status, &n.text, &n.mediaType, &n.media, &n.createdAt}
}

func (n *nullVersion) version() *Version {
	if !n.id.Valid {
		return nil
	}
	return &Version{ID: n.id.V, Status: n.status.V, Text: n.text.V, MediaType: n.mediaType.V, Media: n.media, CreatedAt: n.createdAt.Time}
}

// JSON is where Scan puts a JSON column: into a value, which stays as it is when the column is NULL.
type JSON struct{ To any }

func (j JSON) Scan(src any) error {
	if src == nil {
		return nil
	}
	return json.Unmarshal(src.([]byte), j.To)
}

// Each reads the rows of a query, each into a T.
func Each[T any](ctx context.Context, q Queryer, query string, args []any, scan func(*sql.Rows, *T) error) ([]*T, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*T{}
	for rows.Next() {
		var t T
		if err := scan(rows, &t); err != nil {
			return nil, err
		}
		out = append(out, &t)
	}
	return out, rows.Err()
}

// first is the only row there can be, or NOT_FOUND.
func first[T any](rows []*T, err error) (*T, error) {
	if err == nil && len(rows) == 0 {
		err = httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return rows[0], nil
}

// One is a post of this KOL; of any, if kolID is 0.
func One(ctx context.Context, q Queryer, id, kolID uint64) (*Post, error) {
	return first(Load(ctx, q, `p.id = ? AND ? IN (0, p.kol_id)`, id, kolID))
}

// OfVideo is the post that a video of this KOL is in, with what the rules need of the video.
func OfVideo(ctx context.Context, q Queryer, videoID, kolID uint64) (*Post, *State, error) {
	p, err := first(Load(ctx, q, `p.id = (SELECT post_id FROM videos WHERE id = ?) AND p.kol_id = ?`, videoID, kolID))
	if err != nil {
		return nil, nil, err
	}
	return p, p.video(videoID), nil
}

// Newest is the time of the video in a folder that users could see last (rule 4), 1970 when they can see none.
func Newest(ctx context.Context, q interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}, id uint64) (time.Time, error) {
	var t sql.NullTime
	err := q.QueryRowContext(ctx, `SELECT MAX(v.ready_at) FROM videos v JOIN posts p ON p.id = v.post_id WHERE v.post_id = ? AND v.status = 3 AND p.online = TRUE`,
		id).Scan(&t)
	if !t.Valid {
		t.Time = time.Unix(0, 0).UTC()
	}
	return t.Time, err
}

// Video is a video with all that a back office shows of it.
type Video struct {
	ID          uint64
	Position    uint32
	Title       string
	Status      int
	Reason      *string
	SizeBytes   uint64
	DurationSec *uint32
	CoverKey    *string
	Picture     *media.File // of a folder of pictures, once it is processed
	CreatedAt   time.Time
}

func Videos(ctx context.Context, q Queryer, where string, args ...any) ([]*Video, error) {
	return Each(ctx, q, `SELECT id, position, title, status, reason, size_bytes, duration_sec, cover_key, picture, created_at FROM videos WHERE `+where, args,
		func(rows *sql.Rows, v *Video) error {
			return rows.Scan(&v.ID, &v.Position, &v.Title, &v.Status, &v.Reason, &v.SizeBytes, &v.DurationSec, &v.CoverKey, JSON{&v.Picture}, &v.CreatedAt)
		})
}

// Reviewed are the videos of a post that reviewers see, in the KOL's order.
func Reviewed(ctx context.Context, q Queryer, postID uint64) ([]*Video, error) {
	return Videos(ctx, q, `post_id = ? AND status IN (?, ?, ?) ORDER BY position, id`, postID, VideoPassed, VideoFresh, VideoRefused)
}

// Last is the latest verdict from the desk on a post, nil if there is none. standing leaves out those taken back.
func Last(ctx context.Context, q Queryer, postID uint64, standing bool) (*Verdict, error) {
	rows, err := Each(ctx, q, `SELECT v.id, s.name, v.grade, v.reason, v.text, v.media_type, v.media, v.videos, v.sent_at, v.stamp, v.undone_at, v.created_at
		FROM verdicts v JOIN staff s ON s.id = v.staff_id
		WHERE v.post_id = ? AND v.action = ? AND NOT (? AND v.undone_at IS NOT NULL) ORDER BY v.id DESC LIMIT 1`, []any{postID, ActionJudge, standing},
		func(rows *sql.Rows, v *Verdict) error {
			return rows.Scan(&v.ID, &v.By, &v.Grade, &v.Reason, &v.Text, &v.MediaType, JSON{&v.Media}, JSON{&v.Videos}, &v.SentAt, &v.Stamp, &v.UndoneAt, &v.CreatedAt)
		})
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[0], nil
}

// writer is a transaction that holds a post: the only way anything changes a post, its versions or its videos, but for the
// transcoder (concurrency rule 2).
type writer struct {
	*sql.Tx
	ctx context.Context
	now time.Time
	err error // of the first statement that failed
}

// insert returns the new id. After a statement has failed nothing more is sent: a deadlock ends the transaction in MySQL,
// which would then commit whatever comes next on its own.
func (w *writer) insert(query string, args ...any) uint64 {
	if w.err != nil {
		return 0
	}
	res, err := w.ExecContext(w.ctx, query, args...)
	if err != nil {
		w.err = err
		return 0
	}
	id, _ := res.LastInsertId() // the driver has it from the answer
	return uint64(id)
}

func (w *writer) exec(query string, args ...any) { w.insert(query, args...) }

func (w *writer) log(staffID uint64, what string) {
	if w.err == nil {
		w.err = staff.Log(w.ctx, w.Tx, staffID, what, w.second())
	}
}

// second is now for the columns that hold whole seconds: MySQL would round it, half of the time into the future.
func (w *writer) second() time.Time { return w.now.Truncate(time.Second) }

// write locks the post, does something with it, and answers with what the post is then, nil if it is gone. kolID 0 is any
// KOL's. What the write leaves without a row is deleted from the buckets after the commit.
func (s *Store) write(ctx context.Context, id, kolID uint64, do func(w *writer, p *Post) error) (*Post, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	w := &writer{Tx: tx, ctx: ctx}
	before, err := w.lock(id, kolID)
	if err != nil {
		return nil, err
	}
	w.now = s.Now().UTC().Truncate(time.Microsecond) // not before the lock: ready_at must follow the order of the writes
	if err := do(w, before); w.err != nil || err != nil {
		return nil, cmp.Or(w.err, err)
	}
	after, err := w.settle(id)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		return nil, err
	}
	s.clean(before, after)
	return after, nil
}

// lock begins with the lock and reads after it: the first read without a lock fixes what this transaction sees, and before
// the lock that could be out of date.
func (w *writer) lock(id, kolID uint64) (*Post, error) {
	var live, draft *uint64
	err := w.QueryRowContext(w.ctx, `SELECT live_id, draft_id FROM posts WHERE id = ? AND ? IN (0, kol_id) FOR UPDATE`, id, kolID).Scan(&live, &draft)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	// FORCE INDEX: of a small table MySQL would rather read, and lock, all rows.
	if w.exec(`SELECT id FROM versions FORCE INDEX (PRIMARY) WHERE id IN (?, ?) FOR UPDATE`, live, draft); w.err != nil {
		return nil, w.err
	}
	return One(w.ctx, w, id, kolID)
}

// settle ends every write with the two rules that follow from what the post now is, so no write need think of them. Rule 4:
// a video that users can see for the first time gets its time. Rule 13: a refusal is over once the post is online and
// nothing of it is left that has not passed.
func (w *writer) settle(id uint64) (*Post, error) {
	rows, err := Load(w.ctx, w, `p.id = ?`, id)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	p := rows[0]
	if !p.Online() {
		return p, nil
	}
	if p.Reason != nil && p.Draft == nil && p.Count(VideoUploading, VideoProcessing, VideoFailed, VideoFresh) == 0 {
		p.Reason = nil
		w.exec(`UPDATE posts SET reason = NULL WHERE id = ?`, id)
	}
	for _, v := range p.Videos {
		if v.Status == VideoPassed && !v.Ready {
			w.exec(`UPDATE videos SET ready_at = ? WHERE id = ?`, w.now, v.ID)
		}
	}
	return p, w.err
}

// clean deletes the files that a write has left without a row, off the request (data rule 4). What fails is only logged:
// the transcoder's daily sweep deletes it.
func (s *Store) clean(before, after *Post) {
	kept := map[string]bool{}
	if after != nil {
		for _, key := range after.files() {
			kept[key] = true
		}
	}
	var objects []string
	for _, key := range before.files() {
		if !kept[key] {
			objects = append(objects, media.PostObjects(before.ID, key)...)
		}
	}
	var videos []uint64
	for _, v := range before.Videos {
		if after == nil || after.video(v.ID) == nil {
			videos = append(videos, v.ID)
		}
	}
	if after == nil && before.FrontKey != nil {
		objects = append(objects, media.FrontObject(before.ID, *before.FrontKey))
	}
	if len(objects)+len(videos) == 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		err := media.DeleteKeys(ctx, s.Static, objects)
		for _, id := range videos {
			own, bucket := media.VideoPrefix(id), s.Films
			if before.FolderMedia == OfPictures {
				own, bucket = media.PicturePrefix(id), s.Static
			}
			err = errors.Join(err, media.DeletePrefix(ctx, bucket, own), media.DeletePrefix(ctx, s.Static, media.CoverPrefix(id)))
		}
		if err != nil {
			slog.Error("delete files (the daily sweep retries)", "post_id", before.ID, "err", err.Error())
		}
	}()
}

// Content is what a KOL writes: the text and the files, nil where one is still to be uploaded.
type Content struct {
	Text      string
	MediaType int
	Media     media.Files
}

// saveDraft makes this the version that the KOL saved last.
func (w *writer) saveDraft(postID uint64, c Content) {
	status := Complete
	if slices.Contains(c.Media, nil) {
		status = Uploading
	}
	draft := w.insert(`INSERT INTO versions (post_id, text, media_type, media, status, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		postID, c.Text, c.MediaType, c.Media, status, w.second())
	w.exec(`UPDATE posts SET draft_id = ? WHERE id = ?`, draft, postID)
}

// New is what a post is besides its content.
type New struct {
	Kind        Kind
	FolderMedia Media
	FolderName  string
	Price       *int
}

// Create is K1. key is the page's: the post that already goes by it is the answer to a request that came twice.
func (s *Store) Create(ctx context.Context, kolID uint64, key string, n New, c Content) (*Post, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	w := &writer{Tx: tx, ctx: ctx, now: s.Now().UTC().Truncate(time.Microsecond)}
	id := w.insert(`INSERT INTO posts (kol_id, client_key, kind, folder_media, folder_name, price, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		kolID, key, n.Kind, n.FolderMedia, n.FolderName, n.Price, w.second())
	var me *mysql.MySQLError
	if errors.As(w.err, &me) && me.Number == 1062 {
		tx.Rollback()
		return first(Load(ctx, s.DB, `p.kol_id = ? AND p.client_key = ?`, kolID, key))
	}
	if w.saveDraft(id, c); w.err != nil {
		return nil, w.err
	}
	p, err := One(ctx, tx, id, kolID)
	if err != nil {
		return nil, err
	}
	return p, tx.Commit()
}

// Save is K2: a new version, which takes the place of the draft. from is the version that the page began with; keep has an
// entry for each file, the place in that version of one that stays or nil for one still to be uploaded.
func (s *Store) Save(ctx context.Context, kolID, id, from uint64, text string, mediaType int, keep []*int) (*Post, error) {
	return s.write(ctx, id, kolID, func(w *writer, p *Post) error {
		last := p.W()
		if p.SentAt != nil || from != last.ID {
			return httpx.ErrInvalidState
		}
		files := make(media.Files, len(keep))
		for i, n := range keep {
			if n == nil {
				continue
			}
			if mediaType != last.MediaType || *n < 0 || *n >= len(last.Media) || last.Media[*n] == nil {
				return httpx.InvalidArgument("keep")
			}
			files[i] = last.Media[*n]
		}
		w.saveDraft(id, Content{text, mediaType, files})
		if p.Draft != nil {
			w.exec(`DELETE FROM versions WHERE id = ?`, p.Draft.ID)
		}
		return nil
	})
}

// DropDraft is K3.
func (s *Store) DropDraft(ctx context.Context, kolID, id uint64) (*Post, error) {
	return s.write(ctx, id, kolID, func(w *writer, p *Post) error {
		if p.SentAt != nil || p.Live == nil || p.Draft == nil {
			return httpx.ErrInvalidState
		}
		w.exec(`UPDATE posts SET draft_id = NULL WHERE id = ?`, id)
		w.exec(`DELETE FROM versions WHERE id = ?`, p.Draft.ID)
		return nil
	})
}

// Send is K4. from is the version that the KOL had before him.
func (s *Store) Send(ctx context.Context, kolID, id, from uint64) (*Post, error) {
	return s.write(ctx, id, kolID, func(w *writer, p *Post) error {
		if p.SentAt != nil {
			return nil
		}
		if from != p.W().ID || !p.canSend() {
			return httpx.ErrInvalidState
		}
		w.exec(`UPDATE posts SET sent_at = ? WHERE id = ?`, w.now, id)
		return nil
	})
}

// Cancel is K5.
func (s *Store) Cancel(ctx context.Context, kolID, id uint64) (*Post, error) {
	return s.write(ctx, id, kolID, func(w *writer, p *Post) error {
		w.exec(`UPDATE posts SET sent_at = NULL WHERE id = ?`, id)
		return nil
	})
}

// Delete is K6.
func (s *Store) Delete(ctx context.Context, kolID, id uint64) error {
	_, err := s.write(ctx, id, kolID, func(w *writer, p *Post) error {
		if p.SentAt != nil || p.Live != nil {
			return httpx.ErrInvalidState
		}
		w.exec(`DELETE FROM posts WHERE id = ?`, id)
		w.exec(`DELETE FROM versions WHERE id = ?`, p.Draft.ID)
		for _, v := range p.Videos {
			w.exec(`DELETE FROM videos WHERE id = ?`, v.ID)
		}
		return nil
	})
	return err
}

// SetHidden is K7.
func (s *Store) SetHidden(ctx context.Context, kolID, id uint64, hidden bool) (*Post, error) {
	return s.write(ctx, id, kolID, func(w *writer, p *Post) error {
		if p.Live == nil {
			return httpx.ErrInvalidState
		}
		w.exec(`UPDATE posts SET hidden = ? WHERE id = ?`, hidden, id)
		return nil
	})
}

// SetPinned is K8. A post that is pinned already stays where it is.
func (s *Store) SetPinned(ctx context.Context, kolID, id uint64, pinned bool) (*Post, error) {
	return s.write(ctx, id, kolID, func(w *writer, p *Post) error {
		if pinned != (p.PinnedAt > 0) {
			w.exec(`UPDATE posts SET pinned_at = IF(?, ?, 0) WHERE id = ?`, pinned, w.now.UnixMicro(), id)
		}
		return nil
	})
}

// Change is K9 and K13, the name of the folder and its price; what is nil stays.
func (s *Store) Change(ctx context.Context, kolID, id uint64, folderName *string, price *int) (*Post, error) {
	return s.write(ctx, id, kolID, func(w *writer, p *Post) error {
		if folderName != nil && p.Kind == Plain || price != nil && p.Kind != Paid {
			return httpx.ErrInvalidState
		}
		w.exec(`UPDATE posts SET folder_name = COALESCE(?, folder_name), price = COALESCE(?, price) WHERE id = ?`, folderName, price, id)
		return nil
	})
}

// Shelf are the paid posts of a KOL that he has not hidden, in the order of his page (rule 32).
func Shelf(ctx context.Context, q Queryer, kolID uint64) ([]*Post, error) {
	return Load(ctx, q, `p.kol_id = ? AND p.kind = ? AND p.listed = TRUE ORDER BY p.shelf DESC, p.id DESC`, kolID, Paid)
}

// SetShelf is K14. ids must be exactly the posts of Shelf: else the page is out of date. They trade the places that they
// have among themselves, so what goes online later is still above all of them.
func (s *Store) SetShelf(ctx context.Context, kolID uint64, ids []uint64) error {
	places := func(q Queryer) (places []uint64, err error) {
		rows, err := Each(ctx, q, `SELECT id, shelf FROM posts WHERE kol_id = ? AND kind = ? AND listed = TRUE ORDER BY shelf DESC, id DESC`, []any{kolID, Paid},
			func(rows *sql.Rows, r *[2]uint64) error { return rows.Scan(&r[0], &r[1]) })
		there := []uint64{}
		for _, r := range rows {
			there, places = append(there, r[0]), append(places, r[1])
		}
		slices.Sort(there)
		if err == nil && !slices.Equal(there, slices.Sorted(slices.Values(ids))) {
			err = httpx.ErrInvalidState
		}
		return places, err
	}
	if _, err := places(s.DB); err != nil || len(ids) == 0 { // before the lock too: it must not take posts of others
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	w := &writer{Tx: tx, ctx: ctx}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	// As in lock; by id, so that two of these cannot wait for each other.
	if w.exec(`SELECT id FROM posts FORCE INDEX (PRIMARY) WHERE id IN (?`+strings.Repeat(`, ?`, len(ids)-1)+`) ORDER BY id FOR UPDATE`, args...); w.err != nil {
		return w.err
	}
	shelf, err := places(tx)
	if err != nil {
		return err
	}
	for i, id := range ids {
		w.exec(`UPDATE posts SET shelf = ? WHERE id = ?`, shelf[i], id)
	}
	if w.err != nil {
		return w.err
	}
	return tx.Commit()
}

// The size of a file as uploaded: of a picture, in a post and in a folder, and of a video in a folder.
const (
	MaxPicture = 20 << 20
	maxVideo   = 4 << 30
)

// AddVideo is K10. key is as in Create, and asked for first: the answer to a request that came twice does not depend on
// what the KOL did in between.
func (s *Store) AddVideo(ctx context.Context, kolID, id uint64, key, title string, size uint64) (p *Post, video *Video, err error) {
	p, err = s.write(ctx, id, kolID, func(w *writer, p *Post) error {
		same, err := Videos(ctx, w, `post_id = ? AND client_key = ?`, id, key)
		if err != nil {
			return err
		}
		if len(same) > 0 {
			video = same[0]
			return nil
		}
		if size > maxVideo || p.FolderMedia == OfPictures && size > MaxPicture {
			return httpx.InvalidArgument("size_bytes")
		}
		if p.SentAt != nil || p.Kind == Plain {
			return httpx.ErrInvalidState
		}
		var last uint32 // read on its own: inside the INSERT, it would lock what it reads
		if err := w.QueryRowContext(ctx, `SELECT COALESCE(MAX(position), 0) FROM videos WHERE post_id = ?`, id).Scan(&last); err != nil {
			return err
		}
		video = &Video{Position: last + 1, Title: title, Status: VideoUploading, SizeBytes: size, CreatedAt: w.second()}
		video.ID = w.insert(`INSERT INTO videos (post_id, kol_id, client_key, title, status, size_bytes, position, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			id, p.KolID, key, title, video.Status, size, video.Position, video.CreatedAt)
		return nil
	})
	return p, video, err
}

// writeVideo is write for a video, whose post never changes and may be read before the lock; the video may be gone after it.
func (s *Store) writeVideo(ctx context.Context, videoID, kolID uint64, do func(w *writer, p *Post, v *State) error) error {
	var postID uint64
	err := s.DB.QueryRowContext(ctx, `SELECT post_id FROM videos WHERE id = ?`, videoID).Scan(&postID)
	if errors.Is(err, sql.ErrNoRows) {
		err = httpx.ErrNotFound
	}
	if err != nil {
		return err
	}
	_, err = s.write(ctx, postID, kolID, func(w *writer, p *Post) error {
		v := p.video(videoID)
		if v == nil {
			return httpx.ErrNotFound
		}
		return do(w, p, v)
	})
	return err
}

// DeleteVideo is K11.
func (s *Store) DeleteVideo(ctx context.Context, kolID, videoID uint64) error {
	return s.writeVideo(ctx, videoID, kolID, func(w *writer, p *Post, v *State) error {
		if p.SentAt != nil && (v.Status == VideoProcessing || v.Status == VideoFresh) {
			return httpx.ErrInvalidState
		}
		w.exec(`DELETE FROM videos WHERE id = ?`, videoID)
		return nil
	})
}

// RenameVideo is K12.
func (s *Store) RenameVideo(ctx context.Context, kolID, videoID uint64, title string) (video *Video, err error) {
	err = s.writeVideo(ctx, videoID, kolID, func(w *writer, p *Post, v *State) error {
		if v.Status == VideoRefused {
			return httpx.ErrInvalidState
		}
		w.exec(`UPDATE videos SET title = ? WHERE id = ?`, title, videoID)
		video, err = first(Videos(ctx, w, `id = ?`, videoID))
		return err
	})
	return video, err
}

// SetVideoOrder is K12 too. ids must be exactly the videos that are there: else the page is out of date.
func (s *Store) SetVideoOrder(ctx context.Context, kolID, id uint64, ids []uint64) error {
	_, err := s.write(ctx, id, kolID, func(w *writer, p *Post) error {
		seen := map[uint64]bool{}
		for i, videoID := range ids {
			if p.video(videoID) == nil || seen[videoID] {
				return httpx.ErrInvalidState
			}
			seen[videoID] = true
			w.exec(`UPDATE videos SET position = ? WHERE id = ?`, i, videoID)
		}
		if len(ids) != len(p.Videos) {
			return httpx.ErrInvalidState
		}
		return nil
	})
	return err
}

// CancelDead is V1: nobody will ever be able to judge these submissions, so their KOLs get them back as if they had
// cancelled them themselves. The server runs it every minute.
func (s *Store) CancelDead(ctx context.Context) error {
	waiting, err := Load(ctx, s.DB, `p.sent_at IS NOT NULL`)
	for _, p := range waiting {
		if !p.dead() {
			continue
		}
		_, e := s.write(ctx, p.ID, 0, func(w *writer, p *Post) error {
			if !p.dead() {
				return httpx.ErrInvalidState
			}
			w.exec(`UPDATE posts SET sent_at = NULL WHERE id = ?`, p.ID)
			return nil
		})
		if e == nil {
			slog.Info("cancelled a submission that nobody can judge", "post_id", p.ID)
		} else if !errors.Is(e, httpx.ErrNotFound) && !errors.Is(e, httpx.ErrInvalidState) { // deleted or changed since
			err = errors.Join(err, e)
		}
	}
	return err
}

// Judge is R1: a verdict on the submission that stamp says. grade 0 refuses it for a reason; marks are the videos refused
// each for a reason of its own, whatever becomes of the post.
func (s *Store) Judge(ctx context.Context, staffID, id uint64, stamp []byte, grade int, reason *string, marks map[uint64]string) error {
	_, err := s.write(ctx, id, 0, func(w *writer, p *Post) error {
		if !p.CanJudge() || !bytes.Equal(p.Stamp(*p.SentAt), stamp) {
			return httpx.ErrInvalidState
		}
		videos, err := Reviewed(ctx, w, id)
		if err != nil {
			return err
		}
		marked, left, newVideos, seen := 0, 0, false, []Seen{}
		for _, v := range videos {
			one := Seen{ID: v.ID, Title: v.Title, Before: v.Status}
			if why, ok := marks[v.ID]; ok && v.Status != VideoRefused {
				marked++
				one.Reason = &why
				w.exec(`UPDATE videos SET status = ?, reason = ? WHERE id = ?`, VideoRefused, why, v.ID)
			} else if v.Status != VideoRefused {
				left++
				if v.Status == VideoFresh && grade > 0 {
					newVideos = true
					w.exec(`UPDATE videos SET status = ? WHERE id = ? AND status = ?`, VideoPassed, v.ID, VideoFresh)
				}
			}
			seen = append(seen, one)
		}
		if marked < len(marks) || grade > 0 && p.Live == nil && p.Kind != Plain && left == 0 {
			return httpx.ErrInvalidState
		}
		if grade > 0 {
			w.pass(p, grade, newVideos)
		} else {
			w.exec(`UPDATE posts SET sent_at = NULL, reason = ? WHERE id = ?`, reason, id)
		}
		w.record(p, staffID, ActionJudge, &grade, reason, seen)
		what := "审核" + p.label() + "：" + Grades[grade]
		if reason != nil {
			what += "（" + *reason + "）"
		}
		if marked > 0 {
			what += fmt.Sprintf("，其中 %d 个%s不通过", marked, map[Media]string{OfVideos: "视频", OfPictures: "图片"}[p.FolderMedia])
		}
		w.log(staffID, what)
		return nil
	})
	return err
}

// pass puts what the KOL saved last online. The publish time is that of the click that led here, but only new videos move
// it once there is one (rule 18). A paid post begins at the top of its KOL's shelf (rule 32).
func (w *writer) pass(p *Post, grade int, newVideos bool) {
	at := p.PublishedAt
	if at == nil || newVideos {
		at = p.SentAt
	}
	w.exec(`UPDATE posts SET sent_at = NULL, reason = NULL, down_reason = NULL, live_id = ?, draft_id = NULL, grade = ?, published_at = ?, shelf = IF(?, ?, shelf) WHERE id = ?`,
		p.W().ID, grade, at, p.Kind == Paid && p.Live == nil, w.now.UnixMicro(), p.ID)
	if p.Live != nil && p.Draft != nil {
		w.exec(`DELETE FROM versions WHERE id = ?`, p.Live.ID)
	}
}

// record adds a row to verdicts, about the post as it was before this write. seen is nil for what is about no video.
func (w *writer) record(p *Post, staffID uint64, action int, grade *int, reason *string, seen []Seen) {
	about := p.W()
	var videos, mediaType, files, sentAt, stamp any
	if seen != nil {
		b, _ := json.Marshal(seen) // numbers and strings always marshal
		videos = string(b)
	}
	if action == ActionJudge {
		b, _ := json.Marshal(about.Media.Keys())
		mediaType, files, sentAt, stamp = about.MediaType, string(b), p.SentAt, p.Stamp(*p.SentAt)
	} else if p.Live != nil {
		about = p.Live
	}
	w.exec(`INSERT INTO verdicts (post_id, kol_id, kind, staff_id, action, grade, reason, text, videos, media_type, media, sent_at, stamp, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, p.ID, p.KolID, p.Kind, staffID, action, grade, reason, about.Text, videos, mediaType, files, sentAt, stamp, w.second())
}

// label is the post in the words of the log. One without a folder goes by how its text begins.
func (p *Post) label() string {
	if p.Kind != Plain {
		return " " + p.KolName + " 的《" + p.FolderName + "》"
	}
	text := []rune(p.W().Text)
	return " " + p.KolName + " 的普通帖“" + string(text[:min(len(text), 20)]) + "”"
}

// Regrade is R2.
func (s *Store) Regrade(ctx context.Context, staffID, id uint64, grade int) error {
	_, err := s.write(ctx, id, 0, func(w *writer, p *Post) error {
		if p.Live == nil || *p.Grade == grade { // what has been online has a grade
			return httpx.ErrInvalidState
		}
		w.exec(`UPDATE posts SET grade = ? WHERE id = ?`, grade, id)
		w.record(p, staffID, ActionGrade, &grade, nil, nil)
		w.log(staffID, "改等级"+p.label()+"："+Grades[grade])
		return nil
	})
	return err
}

// TakeDown is R3.
func (s *Store) TakeDown(ctx context.Context, staffID, id uint64, reason string) error {
	_, err := s.write(ctx, id, 0, func(w *writer, p *Post) error {
		if !p.Online() {
			return httpx.ErrInvalidState
		}
		w.exec(`UPDATE posts SET down_reason = ? WHERE id = ?`, reason, id)
		w.record(p, staffID, ActionDown, new(int), &reason, nil)
		w.log(staffID, "下架"+p.label()+"："+reason)
		return nil
	})
	return err
}

// PutBack is R4.
func (s *Store) PutBack(ctx context.Context, staffID, id uint64) error {
	_, err := s.write(ctx, id, 0, func(w *writer, p *Post) error {
		if p.DownReason == nil {
			return httpx.ErrInvalidState
		}
		w.exec(`UPDATE posts SET down_reason = NULL WHERE id = ?`, id)
		w.record(p, staffID, ActionBack, p.Grade, nil, nil)
		w.log(staffID, "恢复"+p.label())
		return nil
	})
	return err
}

// JudgeVideo is R5: with a reason the video is refused, without one it is let through again.
func (s *Store) JudgeVideo(ctx context.Context, staffID, videoID uint64, reason *string) error {
	return s.writeVideo(ctx, videoID, 0, func(w *writer, p *Post, v *State) error {
		from, to, grade, what := VideoRefused, VideoPassed, (*int)(nil), "放回"
		if reason != nil {
			from, to, grade, what = VideoPassed, VideoRefused, new(int), "判为不通过："+*reason
		}
		if v.Status != from {
			return httpx.ErrInvalidState
		}
		video, err := first(Videos(ctx, w, `id = ?`, videoID))
		if err != nil {
			return err
		}
		w.exec(`UPDATE videos SET status = ?, reason = ? WHERE id = ?`, to, reason, videoID)
		w.record(p, staffID, ActionVideo, grade, reason, []Seen{{videoID, video.Title, from, reason}})
		w.log(staffID, "把"+p.label()+"里的《"+video.Title+"》"+what)
		return nil
	})
}

// Undo is R6: the submission that this verdict refused is back in the queue, where it was.
func (s *Store) Undo(ctx context.Context, staffID, verdictID uint64) error {
	var postID uint64
	err := s.DB.QueryRowContext(ctx, `SELECT post_id FROM verdicts WHERE id = ?`, verdictID).Scan(&postID)
	if errors.Is(err, sql.ErrNoRows) {
		err = httpx.ErrNotFound
	}
	if err != nil {
		return err
	}
	_, err = s.write(ctx, postID, 0, func(w *writer, p *Post) error {
		last, err := Last(ctx, w, postID, false)
		if err != nil {
			return err
		}
		if last == nil || last.ID != verdictID || last.Grade > 0 || p.Undo(last) != "yes" {
			return httpx.ErrInvalidState
		}
		alone, err := Each(ctx, w, `SELECT videos FROM verdicts WHERE post_id = ? AND action = ? AND id > ?`, []any{postID, ActionVideo, verdictID},
			func(rows *sql.Rows, v *Verdict) error { return rows.Scan(JSON{&v.Videos}) })
		if err != nil {
			return err
		}
		for _, v := range last.Videos {
			// One that was judged on its own since is where that verdict put it.
			if v.Reason != nil && !slices.ContainsFunc(alone, func(a *Verdict) bool { return a.Videos[0].ID == v.ID }) {
				w.exec(`UPDATE videos SET status = ?, reason = NULL WHERE id = ?`, v.Before, v.ID)
			}
		}
		w.exec(`UPDATE posts SET sent_at = ? WHERE id = ?`, last.SentAt, postID)
		w.exec(`UPDATE verdicts SET undone_at = ?, undone_by = ? WHERE id = ?`, w.second(), staffID, verdictID)
		w.log(staffID, "撤回"+p.label()+"的不通过，放回队列")
		return nil
	})
	return err
}
