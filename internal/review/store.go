package review

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/discover"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/staff"
)

var (
	ErrNotFound     = errors.New("not there, or not this KOL's")
	ErrInvalidState = errors.New("not what was on the screen, or not possible now")
)

type Store struct{ DB *sql.DB }

type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

const postColumns = `id, status, text, media_type, media_count, media_sizes, grade, published_at, pinned_at`

func scanPost(sc interface{ Scan(...any) error }, first any) (*post, error) {
	var p post
	err := sc.Scan(first, &p.ID, &p.Status, &p.Text, &p.MediaType, &p.MediaCount, &p.Sizes, &p.Grade, &p.PublishedAt, &p.PinnedAt)
	return &p, err
}

// StateColumns and StateFrom select a State, of folders f with their posts p and drafts d.
const (
	StateColumns = `f.sent_at, p.status, COALESCE(d.status, 0), (SELECT JSON_ARRAYAGG(status) FROM videos WHERE folder_id = f.id)`
	StateFrom    = ` FROM folders f JOIN posts p ON p.folder_id = f.id LEFT JOIN posts d ON d.edit_of = p.id`
)

// Fields are the destinations of StateColumns.
func (s *State) Fields() []any { return []any{&s.SentAt, &s.PostStatus, &s.DraftStatus, &s.Count} }

// LockFolder is the first step of every transaction that changes a folder of a KOL, its post or its videos (concurrency
// rule 2). They all queue up here, because this is where it says whether the KOL has sent the folder in. If what he sent in
// is no longer there to be judged (a video failed), nothing has said so yet: that is done now, or what this transaction
// does could bring the folder before a reviewer without a click. So in the transaction SentAt says whether the folder waits.
//
// The read without a lock has to be the first of the transaction, and to come after the lock: it fixes what the transaction
// sees, and with an older view it would take back what the KOL has just sent in.
func LockFolder(ctx context.Context, tx *sql.Tx, kolID, folderID uint64) (State, error) {
	var s State
	var one int
	err := tx.QueryRowContext(ctx, `SELECT 1 FROM folders WHERE id = ? AND kol_id = ? FOR UPDATE`, folderID, kolID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return s, ErrNotFound
	}
	if err == nil {
		err = tx.QueryRowContext(ctx, `SELECT `+StateColumns+StateFrom+` WHERE f.id = ?`, folderID).Scan(s.Fields()...)
	}
	if err == nil && s.SentAt != nil && !s.Waits() {
		s.SentAt = nil
		_, err = tx.ExecContext(ctx, `UPDATE folders SET sent_at = NULL WHERE id = ?`, folderID)
	}
	return s, err
}

// WasLive tells whether users could ever see the folder. It goes by the verdicts, which nobody deletes or changes.
func WasLive(ctx context.Context, tx *sql.Tx, folderID uint64) (was bool, err error) {
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM verdicts WHERE folder_id = ? AND grade > 0)`, folderID).Scan(&was)
	return was, err
}

// load reads folders with what is in them. With lock (" FOR UPDATE") it holds the posts and then their drafts, in the
// order of concurrency rule 4: a draft is looked up without a lock and only once its post is held.
func load(ctx context.Context, q queryer, lock string, ids ...uint64) (map[uint64]*folder, error) {
	out := map[uint64]*folder{}
	if len(ids) == 0 {
		return out, nil
	}
	in, args := list(ids)
	posts, drafts := map[uint64]*post{}, map[uint64]*post{} // by folder, and by post
	err := each(ctx, q, `SELECT folder_id, `+postColumns+` FROM posts WHERE folder_id IN `+in+lock, args, func(rows *sql.Rows) error {
		var id uint64
		p, err := scanPost(rows, &id)
		posts[id] = p
		return err
	})
	if err != nil {
		return nil, err
	}
	var draftIDs []uint64
	for _, p := range posts {
		draftIDs = append(draftIDs, p.ID)
	}
	if len(draftIDs) > 0 {
		in, args := list(draftIDs)
		draftIDs = nil
		err = each(ctx, q, `SELECT id FROM posts WHERE edit_of IN `+in, args, func(rows *sql.Rows) error {
			var id uint64
			err := rows.Scan(&id)
			draftIDs = append(draftIDs, id)
			return err
		})
	}
	if err == nil && len(draftIDs) > 0 {
		in, args := list(draftIDs)
		err = each(ctx, q, `SELECT edit_of, `+postColumns+` FROM posts WHERE id IN `+in+lock, args, func(rows *sql.Rows) error {
			var of *uint64 // nil: it has become the post since
			p, err := scanPost(rows, &of)
			if of != nil {
				drafts[*of] = p
			}
			return err
		})
	}
	if err != nil {
		return nil, err
	}
	err = each(ctx, q, `SELECT `+StateColumns+`, f.id, f.name, k.id, k.name, k.avatar_key, k.stopped`+StateFrom+` JOIN kols k ON k.id = f.kol_id WHERE f.id IN `+in, args,
		func(rows *sql.Rows) error {
			var f folder
			err := rows.Scan(append(f.Fields(), &f.ID, &f.Name, &f.KolID, &f.KolName, &f.AvatarKey, &f.Stopped)...)
			if f.Post = posts[f.ID]; f.Post != nil { // else it was made between the reads
				f.Draft = drafts[f.Post.ID]
				out[f.ID] = &f
			}
			return err
		})
	if err != nil {
		return nil, err
	}
	return out, each(ctx, q, `SELECT folder_id, id, status, title, duration_sec, cover_key, reason, ready_at IS NOT NULL, published_at FROM videos
		WHERE folder_id IN `+in+` AND status IN (3, 5, 6) ORDER BY position, id`, args, func(rows *sql.Rows) error {
		var id uint64
		var v video
		err := rows.Scan(&id, &v.ID, &v.Status, &v.Title, &v.DurationSec, &v.CoverKey, &v.Reason, &v.WasLive, &v.PublishedAt)
		if f := out[id]; f != nil {
			f.Videos = append(f.Videos, v)
		}
		return err
	})
}

func list(ids []uint64) (string, []any) {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return "(" + strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",") + ")", args
}

func each(ctx context.Context, q queryer, query string, args []any, row func(*sql.Rows) error) error {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := row(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

// Queue is every folder that a reviewer can judge now, the longest waiting first.
func (s *Store) Queue(ctx context.Context) ([]*folder, error) {
	var ids []uint64
	err := each(ctx, s.DB, `SELECT id FROM folders WHERE sent_at IS NOT NULL`, nil, func(rows *sql.Rows) error {
		var id uint64
		err := rows.Scan(&id)
		ids = append(ids, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	folders, err := load(ctx, s.DB, "", ids...)
	if err != nil {
		return nil, err
	}
	var out []*folder
	for _, f := range folders {
		if f.queued() {
			out = append(out, f)
		}
	}
	slices.SortFunc(out, func(a, b *folder) int { return cmp.Or(a.SentAt.Compare(*b.SentAt), cmp.Compare(a.ID, b.ID)) })
	return out, nil
}

// queued leaves out what a reviewer could judge, were its KOL not stopped.
func (f *folder) queued() bool { return f.ready() && !f.Stopped }

// Folder is one folder with its last verdict from the desk and its last one of any kind.
func (s *Store) Folder(ctx context.Context, id uint64) (f *folder, last, latest *verdict, err error) {
	folders, err := load(ctx, s.DB, "", id)
	if err == nil && folders[id] == nil {
		err = ErrNotFound
	}
	if err == nil {
		latest, err = lastVerdict(ctx, s.DB, id, kindChange)
	}
	if err == nil {
		last, err = lastVerdict(ctx, s.DB, id, kindChange-1)
	}
	return folders[id], last, latest, err
}

// lastVerdict is the last one on a folder of a kind up to max, nil if there is none.
func lastVerdict(ctx context.Context, q queryer, folderID uint64, max int) (*verdict, error) {
	v := verdict{FolderID: folderID}
	var media, videos []byte
	err := q.QueryRowContext(ctx, `SELECT v.kind, v.grade, v.reason, v.text, v.media, v.videos, v.sent_at, v.created_at, s.name
		FROM verdicts v JOIN staff s ON s.id = v.staff_id WHERE v.folder_id = ? AND v.kind <= ? ORDER BY v.id DESC LIMIT 1`, folderID, max).
		Scan(&v.Kind, &v.Grade, &v.Reason, &v.Text, &media, &videos, &v.SentAt, &v.CreatedAt, &v.By)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err == nil && media != nil {
		err = errors.Join(json.Unmarshal(media, &v.Media), json.Unmarshal(videos, &v.Videos))
	}
	return &v, err
}

// lock starts the transaction of a verdict. It holds the KOL's row first, so that nobody stops the KOL meanwhile, then
// the folder, its post and the draft of that (concurrency rule 6).
func (s *Store) lock(ctx context.Context, folderID uint64) (*sql.Tx, *folder, error) {
	var kolID uint64
	err := s.DB.QueryRowContext(ctx, `SELECT kol_id FROM folders WHERE id = ?`, folderID).Scan(&kolID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	var one int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM kols WHERE id = ? FOR SHARE`, kolID).Scan(&one)
	if err == nil {
		_, err = LockFolder(ctx, tx, kolID, folderID)
	}
	var folders map[uint64]*folder
	if err == nil {
		folders, err = load(ctx, tx, " FOR UPDATE", folderID)
	}
	if err != nil {
		tx.Rollback()
		return nil, nil, err
	}
	return tx, folders[folderID], nil
}

// Judge is a verdict from the desk on all that waits in a folder. reason is nil when it passes. It returns the id of the
// post that the draft has replaced, 0 for none: its files are the caller's to delete.
func (s *Store) Judge(ctx context.Context, folderID uint64, version string, grade int, reason *string, marks map[uint64]*string, staffID uint64, now time.Time) (uint64, error) {
	tx, f, err := s.lock(ctx, folderID)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	switch {
	case f.Stopped:
		return 0, ErrNotFound
	case !f.ready() || f.version() != version: // the version knows nothing of videos that are still being transcoded
		return 0, ErrInvalidState
	}
	for id := range marks {
		if !slices.ContainsFunc(f.Videos, func(v video) bool { return v.ID == id }) {
			return 0, httpx.InvalidArgument("videos")
		}
	}
	latest, err := lastVerdict(ctx, tx, folderID, kindChange)
	if err != nil {
		return 0, err
	}
	j, live, replaced := f.subject(), f.Post.ID, uint64(0)
	if f.Draft != nil && (grade > 0 || !f.online()) { // the old version has no readers from now on, or had none anyway
		if err = Replace(ctx, tx, folderID, f.Post.ID, j.ID, f.Post.PinnedAt); err != nil {
			return 0, err
		}
		live, replaced = j.ID, f.Post.ID
	}
	alone := f.online() && f.Draft == nil // nothing but new videos
	switch {
	case alone && grade > 0: // the post stays hidden if it is
		_, err = tx.ExecContext(ctx, `UPDATE posts SET grade = ? WHERE id = ?`, grade, j.ID)
	case grade > 0:
		_, err = tx.ExecContext(ctx, `UPDATE posts SET status = ?, grade = ?, reason = NULL WHERE id = ?`, discover.StatusPublished, grade, j.ID)
	case !alone:
		_, err = tx.ExecContext(ctx, `UPDATE posts SET status = ?, reason = ? WHERE id = ?`, discover.StatusRefused, reason, j.ID)
	}
	if err != nil {
		return 0, err
	}
	refused := 0
	for _, v := range f.Videos {
		status, why := f.after(v, marks, reason)
		if marks[v.ID] != nil {
			refused++
		}
		if err := setVideo(ctx, tx, v, status, why, *f.SentAt, now); err != nil {
			return 0, err
		}
	}
	seen := make([]seenVideo, len(f.Videos))
	for i, v := range f.Videos {
		seen[i] = seenVideo{v.ID, v.Title}
	}
	err = insertVerdict(ctx, tx, verdict{FolderID: folderID, KolID: f.KolID, StaffID: staffID, Kind: f.kind(latest), Grade: grade, Reason: reason,
		Text: j.Text, Media: j.hashes(), Videos: seen, SentAt: *f.SentAt, CreatedAt: now})
	if err == nil {
		_, err = tx.ExecContext(ctx, `UPDATE folders SET sent_at = NULL WHERE id = ?`, folderID)
	}
	if err == nil && (grade > 0 || f.online()) {
		err = SetPublishedAt(ctx, tx, folderID, live)
	}
	what := fmt.Sprintf("审核%s：%s", f.label(), said(grade, reason))
	if refused > 0 {
		what += fmt.Sprintf("，其中 %d 个视频不通过", refused)
	}
	if err == nil {
		err = staff.Log(ctx, tx, staffID, what, now)
	}
	if err != nil {
		return 0, err
	}
	return replaced, tx.Commit()
}

func (f *folder) label() string { return " " + f.KolName + " 的《" + f.Name + "》" }

// setVideo gives a video its status; sentAt is when the KOL sent it in.
func setVideo(ctx context.Context, tx *sql.Tx, v video, status int, reason *string, sentAt, now time.Time) error {
	if status == v.Status && (reason == nil || v.Reason != nil && *reason == *v.Reason) {
		return nil
	}
	q, args := `UPDATE videos SET status = ?, reason = ?`, []any{status, reason}
	if status == videoPlayable { // once: a video that comes back after a takedown is not new to those who saved it
		q, args = q+`, ready_at = COALESCE(ready_at, ?), published_at = COALESCE(published_at, ?)`, append(args, now, sentAt)
	}
	_, err := tx.ExecContext(ctx, q+` WHERE id = ?`, append(args, v.ID)...)
	return err
}

func insertVerdict(ctx context.Context, tx *sql.Tx, v verdict) error {
	var media, videos any
	if v.Kind != kindChange {
		m, err1 := json.Marshal(v.Media)
		s, err2 := json.Marshal(v.Videos)
		if err := errors.Join(err1, err2); err != nil {
			return err
		}
		media, videos = string(m), string(s)
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO verdicts (folder_id, kol_id, staff_id, kind, grade, reason, text, media, videos, sent_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, v.FolderID, v.KolID, v.StaffID, v.Kind, v.Grade, v.Reason, v.Text, media, videos, v.SentAt, v.CreatedAt)
	return err
}

// Replace puts a new version in the place of a post, which the caller holds. The files of the post, which is gone, are the
// caller's to delete after the commit.
func Replace(ctx context.Context, tx *sql.Tx, folderID, postID, newID, pinnedAt uint64) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM posts WHERE id = ?`, postID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE posts SET folder_id = ?, edit_of = NULL, pinned_at = ? WHERE id = ?`, folderID, pinnedAt, newID)
	return err
}

// SetPublishedAt works out the publish time of an online post, whose folder the caller holds: when the KOL sent in the
// newest of the videos that users can see, or, if they can see none, the post that passed first. The two reads stand alone
// because inside the UPDATE they would lock what they read.
func SetPublishedAt(ctx context.Context, tx *sql.Tx, folderID, postID uint64) error {
	var at time.Time
	err := tx.QueryRowContext(ctx, `SELECT sent_at FROM verdicts WHERE folder_id = ? AND grade > 0 ORDER BY id LIMIT 1`, folderID).Scan(&at)
	if err != nil {
		return err
	}
	var newest sql.NullTime
	if err := tx.QueryRowContext(ctx, `SELECT MAX(published_at) FROM videos WHERE folder_id = ? AND status = ?`, folderID, videoPlayable).Scan(&newest); err != nil {
		return err
	}
	if newest.Valid {
		at = newest.Time
	}
	_, err = tx.ExecContext(ctx, `UPDATE posts SET published_at = ? WHERE id = ?`, at, postID)
	return err
}

// Change is a verdict given later, on the post as it stands: another grade, a takedown, or back online. What waits goes on
// waiting.
func (s *Store) Change(ctx context.Context, folderID uint64, version string, grade int, reason *string, staffID uint64, now time.Time) error {
	tx, f, err := s.lock(ctx, folderID)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if f.version() != version {
		return ErrInvalidState
	}
	last, err := lastVerdict(ctx, tx, folderID, kindChange-1)
	var wasLive bool
	if err == nil {
		wasLive, err = WasLive(ctx, tx, folderID)
	}
	if err != nil {
		return err
	}
	what := "改等级"
	switch {
	case f.online() && grade > 0:
		_, err = tx.ExecContext(ctx, `UPDATE posts SET grade = ? WHERE id = ?`, grade, f.Post.ID)
	case f.online():
		what = "下架"
		_, err = tx.ExecContext(ctx, `UPDATE posts SET status = ?, reason = ?, published_at = NULL WHERE id = ?`, discover.StatusRefused, reason, f.Post.ID)
		for _, v := range f.Videos {
			if err == nil && v.Status == videoPlayable {
				err = setVideo(ctx, tx, v, videoFresh, nil, now, now)
			}
		}
	case f.PostStatus == discover.StatusRefused && grade > 0 && !f.Stopped && !(f.Waits() && f.Draft != nil): // or an old version comes back that nobody is looking at
		what = "恢复"
		_, err = tx.ExecContext(ctx, `UPDATE posts SET status = ?, grade = ?, reason = NULL WHERE id = ?`, discover.StatusPublished, grade, f.Post.ID)
		for _, v := range f.Videos {
			if err == nil && v.restores(wasLive, last) {
				err = setVideo(ctx, tx, v, videoPlayable, nil, last.SentAt, now)
			}
		}
	default:
		return ErrInvalidState
	}
	if err != nil {
		return err
	}
	err = insertVerdict(ctx, tx, verdict{FolderID: folderID, KolID: f.KolID, StaffID: staffID, Kind: kindChange, Grade: grade, Reason: reason,
		Text: f.Post.Text, SentAt: last.SentAt, CreatedAt: now})
	if err == nil && what == "恢复" {
		err = SetPublishedAt(ctx, tx, folderID, f.Post.ID)
	}
	if err == nil {
		err = staff.Log(ctx, tx, staffID, what+f.label()+"："+said(grade, reason), now)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// SetVideo turns a video of an online post down, or lets it be seen again (reason nil).
func (s *Store) SetVideo(ctx context.Context, videoID uint64, reason *string, staffID uint64, now time.Time) error {
	var folderID uint64
	err := s.DB.QueryRowContext(ctx, `SELECT folder_id FROM videos WHERE id = ?`, videoID).Scan(&folderID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	tx, f, err := s.lock(ctx, folderID)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	i := slices.IndexFunc(f.Videos, func(v video) bool { return v.ID == videoID })
	from, to, what := videoPlayable, VideoRefused, "不通过"
	if reason == nil {
		from, to, what = VideoRefused, videoPlayable, "恢复"
	} else {
		what = said(0, reason)
	}
	if i < 0 || f.Videos[i].Status != from || !f.online() {
		return ErrInvalidState
	}
	last, err := lastVerdict(ctx, tx, folderID, kindChange-1)
	if err == nil {
		err = setVideo(ctx, tx, f.Videos[i], to, reason, last.SentAt, now)
	}
	if err == nil {
		err = SetPublishedAt(ctx, tx, folderID, f.Post.ID)
	}
	if err == nil {
		err = staff.Log(ctx, tx, staffID, "单个视频"+f.label()+"里的《"+f.Videos[i].Title+"》："+what, now)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// Again puts what was turned down last back into the queue, where it was: the KOL has not sent in anything else.
func (s *Store) Again(ctx context.Context, folderID uint64, version string, staffID uint64, now time.Time) error {
	tx, f, err := s.lock(ctx, folderID)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	last, err := lastVerdict(ctx, tx, folderID, kindChange-1)
	if err != nil {
		return err
	}
	if f.version() != version || !f.again(last) {
		return ErrInvalidState
	}
	_, err = tx.ExecContext(ctx, `UPDATE folders SET sent_at = ? WHERE id = ?`, last.SentAt, folderID)
	if err == nil {
		err = staff.Log(ctx, tx, staffID, "放回待审核"+f.label(), now)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// Desk is what the desk shows around the item: who sits at it, and how many verdicts all reviewers gave today, by grade.
// What was changed later is no verdict of the desk.
func (s *Store) Desk(ctx context.Context, staffID uint64, now time.Time) (name string, today [4]int, err error) {
	if err = s.DB.QueryRowContext(ctx, `SELECT name FROM staff WHERE id = ?`, staffID).Scan(&name); err != nil {
		return name, today, err
	}
	y, m, d := now.In(Beijing).Date()
	err = each(ctx, s.DB, `SELECT grade, COUNT(*) FROM verdicts WHERE kind <> ? AND created_at >= ? GROUP BY grade`,
		[]any{kindChange, time.Date(y, m, d, 0, 0, 0, 0, Beijing).UTC()}, func(rows *sql.Rows) error {
			var grade, n int
			err := rows.Scan(&grade, &n)
			today[grade] = n
			return err
		})
	return name, today, err
}

// Facts are what an item shows beside the folder itself: who has saved it, and the submit time of the post that passed
// first, nil before that.
func (s *Store) Facts(ctx context.Context, folderID uint64) (saves int, first *time.Time, err error) {
	err = s.DB.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM user_saves WHERE folder_id = ?),
		(SELECT sent_at FROM verdicts WHERE folder_id = ? AND grade > 0 ORDER BY id LIMIT 1)`, folderID, folderID).Scan(&saves, &first)
	return saves, first, err
}

type historyRow struct {
	ID            uint64
	FolderID      *uint64 // nil when the KOL has deleted the folder, as Folder
	At            time.Time
	By, Kol, Text string
	Folder        *string
	Kind, Grade   int
	Reason        *string
}

// History lists verdicts, the last first, with the names of today; before is the id of the last one of the page before.
func (s *Store) History(ctx context.Context, search string, grade *int, before uint64, limit int) ([]historyRow, error) {
	q, args := `SELECT v.id, f.id, v.created_at, s.name, k.name, v.text, f.name, v.kind, v.grade, v.reason
		FROM verdicts v JOIN staff s ON s.id = v.staff_id JOIN kols k ON k.id = v.kol_id LEFT JOIN folders f ON f.id = v.folder_id WHERE v.id < ?`, []any{before}
	if grade != nil {
		q, args = q+` AND v.grade = ?`, append(args, *grade)
	}
	if search != "" {
		like := httpx.Like(search)
		q, args = q+` AND (k.name LIKE ? OR v.text LIKE ? OR f.name LIKE ? OR s.name LIKE ?)`, append(args, like, like, like, like)
	}
	var out []historyRow
	err := each(ctx, s.DB, q+` ORDER BY v.id DESC LIMIT ?`, append(args, limit), func(rows *sql.Rows) error {
		var r historyRow
		err := rows.Scan(&r.ID, &r.FolderID, &r.At, &r.By, &r.Kol, &r.Text, &r.Folder, &r.Kind, &r.Grade, &r.Reason)
		out = append(out, r)
		return err
	})
	return out, err
}

type liveRow struct {
	FolderID, PostID    uint64
	Kol, Text, Folder   string
	PublishedAt, RankAt time.Time
	Grade, Saves        int
}

// Live lists the published posts in the order users get them; after is the last of the page before, nil on the first.
func (s *Store) Live(ctx context.Context, after *liveRow, limit int) ([]liveRow, error) {
	q, args := `SELECT f.id, p.id, k.name, p.text, f.name, p.published_at, p.rank_at, p.grade, (SELECT COUNT(*) FROM user_saves s WHERE s.folder_id = f.id)
		FROM posts p JOIN kols k ON k.id = p.kol_id JOIN folders f ON f.id = p.folder_id WHERE p.status = ?`, []any{discover.StatusPublished}
	if after != nil {
		q, args = q+` AND (p.rank_at < ? OR p.rank_at = ? AND p.id < ?)`, append(args, after.RankAt, after.RankAt, after.PostID)
	}
	var out []liveRow
	err := each(ctx, s.DB, q+` ORDER BY p.rank_at DESC, p.id DESC LIMIT ?`, append(args, limit), func(rows *sql.Rows) error {
		var r liveRow
		err := rows.Scan(&r.FolderID, &r.PostID, &r.Kol, &r.Text, &r.Folder, &r.PublishedAt, &r.RankAt, &r.Grade, &r.Saves)
		out = append(out, r)
		return err
	})
	return out, err
}

// Film is what playing a video of a folder takes. ErrNotFound unless it is transcoded.
func (s *Store) Film(ctx context.Context, videoID uint64) (playlist string, key []byte, err error) {
	err = s.DB.QueryRowContext(ctx, `SELECT playlist, enc_key FROM videos WHERE id = ? AND status IN (3, 5, 6)`, videoID).Scan(&playlist, &key)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return playlist, key, err
}
