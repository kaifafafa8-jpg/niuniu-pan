package review

import (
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
	ErrNotFound     = errors.New("no such folder")
	ErrInvalidState = errors.New("not what the reviewer saw, or not possible now")
)

type Store struct{ DB *sql.DB }

type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

const postColumns = `id, status, text, media_type, media_count, media_sizes, grade, published_at, pinned_at, created_at`

func scanPost(sc interface{ Scan(...any) error }, first any) (*post, error) {
	var p post
	err := sc.Scan(first, &p.ID, &p.Status, &p.Text, &p.MediaType, &p.MediaCount, &p.Sizes, &p.Grade, &p.PublishedAt, &p.PinnedAt, &p.CreatedAt)
	return &p, err
}

// load reads folders with what is in them. With lock (" FOR UPDATE") it holds the posts and then their edits, in the
// order of concurrency rule 4: an edit is looked up without a lock and only once its post is held, and the first read
// without a lock is the one that fixes what a transaction sees, so everything read here is of after that.
func load(ctx context.Context, q queryer, lock string, ids ...uint64) (map[uint64]*folder, error) {
	out := map[uint64]*folder{}
	if len(ids) == 0 {
		return out, nil
	}
	in, args := list(ids)
	posts, edits := map[uint64]*post{}, map[uint64]*post{} // by folder, and by post
	err := each(ctx, q, `SELECT folder_id, `+postColumns+` FROM posts WHERE folder_id IN `+in+lock, args, func(rows *sql.Rows) error {
		var id uint64
		p, err := scanPost(rows, &id)
		posts[id] = p
		return err
	})
	if err != nil {
		return nil, err
	}
	var editIDs []uint64
	for _, p := range posts {
		editIDs = append(editIDs, p.ID)
	}
	if len(editIDs) > 0 {
		in, args := list(editIDs)
		editIDs = nil
		err = each(ctx, q, `SELECT id FROM posts WHERE edit_of IN `+in, args, func(rows *sql.Rows) error {
			var id uint64
			err := rows.Scan(&id)
			editIDs = append(editIDs, id)
			return err
		})
	}
	if err == nil && len(editIDs) > 0 {
		in, args := list(editIDs)
		err = each(ctx, q, `SELECT edit_of, `+postColumns+` FROM posts WHERE id IN `+in+lock, args, func(rows *sql.Rows) error {
			var of *uint64 // nil: it has become the post since
			p, err := scanPost(rows, &of)
			if of != nil {
				edits[*of] = p
			}
			return err
		})
	}
	if err != nil {
		return nil, err
	}
	err = each(ctx, q, `SELECT f.id, f.name, k.id, k.name, k.avatar_key, k.stopped FROM folders f JOIN kols k ON k.id = f.kol_id WHERE f.id IN `+in, args,
		func(rows *sql.Rows) error {
			var f folder
			err := rows.Scan(&f.ID, &f.Name, &f.KolID, &f.KolName, &f.AvatarKey, &f.Stopped)
			if f.Post = posts[f.ID]; f.Post != nil {
				f.Edit = edits[f.Post.ID]
			}
			out[f.ID] = &f
			return err
		})
	if err != nil {
		return nil, err
	}
	return out, each(ctx, q, `SELECT folder_id, id, status, title, duration_sec, cover_key, reason, created_at FROM videos
		WHERE folder_id IN `+in+` AND status IN (2, 3, 5, 6) ORDER BY position, id`, args, func(rows *sql.Rows) error {
		var id uint64
		var v video
		err := rows.Scan(&id, &v.ID, &v.Status, &v.Title, &v.DurationSec, &v.CoverKey, &v.Reason, &v.CreatedAt)
		if f := out[id]; f == nil { // deleted between the reads
		} else if v.Status == videoTranscoding {
			f.Transcoding = true
		} else {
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

// Queue is everything that waits, the longest first. It is worked out every time; nothing in the database says that a
// folder is in it.
func (s *Store) Queue(ctx context.Context) ([]*folder, error) {
	var ids []uint64
	err := each(ctx, s.DB, `SELECT folder_id FROM posts WHERE status = 4 AND folder_id IS NOT NULL
		UNION SELECT p.folder_id FROM posts e JOIN posts p ON p.id = e.edit_of WHERE e.status = 4
		UNION SELECT v.folder_id FROM videos v JOIN posts p ON p.folder_id = v.folder_id WHERE v.status = 5 AND p.status IN (5, 6)`, nil,
		func(rows *sql.Rows) error {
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
	since := map[*folder]time.Time{}
	var out []*folder
	for _, f := range folders {
		if at, ok := f.queued(); ok {
			since[f] = at
			out = append(out, f)
		}
	}
	slices.SortFunc(out, func(a, b *folder) int {
		if d := since[a].Compare(since[b]); d != 0 {
			return d
		}
		return int(a.ID) - int(b.ID)
	})
	return out, nil
}

// queued leaves out what waits but not for a reviewer.
func (f *folder) queued() (time.Time, bool) {
	since, ok := f.waiting()
	return since, ok && !f.Stopped && !f.Transcoding
}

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
// the folder, its post and the edit of that (concurrency rule 6).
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
		err = tx.QueryRowContext(ctx, `SELECT 1 FROM folders WHERE id = ? FOR UPDATE`, folderID).Scan(&one)
	}
	var f *folder
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	} else if err == nil {
		var folders map[uint64]*folder
		if folders, err = load(ctx, tx, " FOR UPDATE", folderID); err == nil {
			f = folders[folderID]
		}
	}
	if err != nil {
		tx.Rollback()
		return nil, nil, err
	}
	return tx, f, nil
}

// Judge is a verdict from the desk on all that waits in a folder. reason is nil when it passes. It returns the id of the
// post that the new version has replaced, 0 for none: its files are the caller's to delete.
func (s *Store) Judge(ctx context.Context, folderID uint64, version string, grade int, reason *string, marks map[uint64]*string, staffID uint64, now time.Time) (uint64, error) {
	tx, f, err := s.lock(ctx, folderID)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	since, ok := f.waiting()
	switch {
	case f.Stopped || f.Post == nil:
		return 0, ErrNotFound
	case !ok || f.version() != version:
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
	j, was, live, replaced := f.subject(), f.Post.online(), f.Post.ID, uint64(0)
	switch {
	case grade > 0 && j == f.Edit:
		if err = Replace(ctx, tx, folderID, f.Post.ID, j.ID, f.Post.PinnedAt); err == nil {
			_, err = tx.ExecContext(ctx, `UPDATE posts SET status = ?, grade = ? WHERE id = ?`, discover.StatusPublished, grade, j.ID)
		}
		live, replaced = j.ID, f.Post.ID
	case grade > 0 && was: // new videos only; the post stays hidden if it is
		_, err = tx.ExecContext(ctx, `UPDATE posts SET grade = ? WHERE id = ?`, grade, j.ID)
	case grade > 0:
		_, err = tx.ExecContext(ctx, `UPDATE posts SET status = ?, grade = ?, reason = NULL WHERE id = ?`, discover.StatusPublished, grade, j.ID)
	case j.Status == discover.StatusWaiting:
		_, err = tx.ExecContext(ctx, `UPDATE posts SET status = ?, reason = ? WHERE id = ?`, discover.StatusRefused, reason, j.ID)
	}
	if err != nil {
		return 0, err
	}
	is, refused := was || grade > 0, 0
	for _, v := range f.Videos {
		status, why := v.after(marks, reason, was, is)
		if marks[v.ID] != nil {
			refused++
		}
		if err := setVideo(ctx, tx, v, status, why, now); err != nil {
			return 0, err
		}
	}
	seen := make([]seenVideo, len(f.Videos))
	for i, v := range f.Videos {
		seen[i] = seenVideo{v.ID, v.Title}
	}
	err = insertVerdict(ctx, tx, verdict{FolderID: folderID, KolID: f.KolID, StaffID: staffID, Kind: f.kind(latest), Grade: grade, Reason: reason,
		Text: j.Text, Media: j.hashes(), Videos: seen, SentAt: since, CreatedAt: now})
	if err == nil && is {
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

func setVideo(ctx context.Context, tx *sql.Tx, v video, status int, reason *string, now time.Time) error {
	if status == v.Status && (reason == nil || v.Reason != nil && *reason == *v.Reason) {
		return nil
	}
	q, args := `UPDATE videos SET status = ?, reason = ?`, []any{status, reason}
	if status == videoPlayable { // once: a video that comes back after a takedown is not new to those who saved it
		q, args = q+`, ready_at = COALESCE(ready_at, ?)`, append(args, now)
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

// Replace puts an edit in the place of its post, both of which the caller holds. The files of the post, which is gone,
// are the caller's to delete after the commit.
func Replace(ctx context.Context, tx *sql.Tx, folderID, postID, editID, pinnedAt uint64) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM posts WHERE id = ?`, postID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE posts SET folder_id = ?, edit_of = NULL, pinned_at = ? WHERE id = ?`, folderID, pinnedAt, editID)
	return err
}

// SetPublishedAt works out the publish time of an online post, whose folder the caller holds: the upload time of the
// newest video users can see, but not before the post that passed first was sent in. That one's verdict outlives it, so
// posting the same folder again brings nobody back to the top. The two reads stand alone because inside the UPDATE they
// would lock what they read.
func SetPublishedAt(ctx context.Context, tx *sql.Tx, folderID, postID uint64) error {
	var at time.Time
	err := tx.QueryRowContext(ctx, `SELECT sent_at FROM verdicts WHERE folder_id = ? AND grade > 0 ORDER BY id LIMIT 1`, folderID).Scan(&at)
	if err != nil {
		return err
	}
	var newest sql.NullTime
	if err := tx.QueryRowContext(ctx, `SELECT MAX(created_at) FROM videos WHERE folder_id = ? AND status = ?`, folderID, videoPlayable).Scan(&newest); err != nil {
		return err
	}
	if newest.Time.After(at) {
		at = newest.Time
	}
	_, err = tx.ExecContext(ctx, `UPDATE posts SET published_at = ? WHERE id = ?`, at, postID)
	return err
}

// Change is a verdict given later, on the post as it stands: another grade, a takedown, or back online. A folder that users
// have saved can be taken down whatever its KOL has done with the post since: deleted it, or begun another.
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
	if err != nil {
		return err
	}
	visible := slices.ContainsFunc(f.Videos, func(v video) bool { return v.Status == videoPlayable })
	what := "改等级"
	switch {
	case f.Post.online() && grade > 0:
		_, err = tx.ExecContext(ctx, `UPDATE posts SET grade = ? WHERE id = ?`, grade, f.Post.ID)
	case grade == 0 && (f.Post.online() || visible):
		what = "下架"
		if f.Post.online() {
			_, err = tx.ExecContext(ctx, `UPDATE posts SET status = ?, reason = ?, published_at = NULL WHERE id = ?`, discover.StatusRefused, reason, f.Post.ID)
		}
		for _, v := range f.Videos {
			if err == nil && v.Status == videoPlayable {
				err = setVideo(ctx, tx, v, videoWaiting, nil, now)
			}
		}
	case f.Post != nil && f.Post.Status == discover.StatusRefused && grade > 0 && !f.Stopped:
		what = "恢复"
		_, err = tx.ExecContext(ctx, `UPDATE posts SET status = ?, grade = ?, reason = NULL WHERE id = ?`, discover.StatusPublished, grade, f.Post.ID)
		for _, v := range f.Videos {
			if err == nil && v.Status == videoWaiting && last.saw(v.ID) { // not what nobody has looked at yet
				err = setVideo(ctx, tx, v, videoPlayable, nil, now)
			}
		}
	default:
		return ErrInvalidState
	}
	if err != nil {
		return err
	}
	text := ""
	if f.Post != nil {
		text = f.Post.Text
	}
	err = insertVerdict(ctx, tx, verdict{FolderID: folderID, KolID: f.KolID, StaffID: staffID, Kind: kindChange, Grade: grade, Reason: reason,
		Text: text, SentAt: last.SentAt, CreatedAt: now})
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
	from, to, what := videoPlayable, videoRefused, "不通过"
	if reason == nil {
		from, to, what = videoRefused, videoPlayable, "恢复"
	} else {
		what = said(0, reason)
	}
	if i < 0 || f.Videos[i].Status != from || !f.Post.online() {
		return ErrInvalidState
	}
	err = setVideo(ctx, tx, f.Videos[i], to, reason, now)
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

// Again puts what was turned down last back into the queue: the new version, or the post.
func (s *Store) Again(ctx context.Context, folderID uint64, version string, staffID uint64, now time.Time) error {
	tx, f, err := s.lock(ctx, folderID)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	latest, err := lastVerdict(ctx, tx, folderID, kindChange)
	if err != nil {
		return err
	}
	p := f.refused(latest)
	if p == nil || f.version() != version {
		return ErrInvalidState
	}
	_, err = tx.ExecContext(ctx, `UPDATE posts SET status = ?, reason = NULL WHERE id = ?`, discover.StatusWaiting, p.ID)
	if err == nil {
		err = staff.Log(ctx, tx, staffID, "放回待审核"+f.label(), now)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// refused is what Again can put back. Nothing while a newer version is on its way or waits already. With the post and its
// edit both turned down it is the one that was last: the edit if the last verdict was on what the KOL sent in then.
func (f *folder) refused(latest *verdict) *post {
	post := f.Post != nil && f.Post.Status == discover.StatusRefused
	edit := f.Edit != nil && f.Edit.Status == discover.StatusRefused
	switch {
	case edit && f.Post.Status == discover.StatusWaiting: // put back before, and what the desk judges next
	case edit && (!post || latest.Kind != kindChange && latest.SentAt.Equal(f.Edit.CreatedAt)):
		return f.Edit
	case post && (edit || f.Edit == nil || f.Edit.Status == discover.StatusFailed):
		return f.Post
	}
	return nil
}

// Desk is what the desk shows around the item: who sits at it, and how many folders were given the top grade today. A
// post that keeps it after an edit does not count again.
func (s *Store) Desk(ctx context.Context, staffID uint64, now time.Time) (name string, top int, err error) {
	y, m, d := now.In(Beijing).Date()
	err = s.DB.QueryRowContext(ctx, `SELECT name, (SELECT COUNT(DISTINCT folder_id) FROM verdicts WHERE grade = 1 AND kind NOT IN (3, 4) AND created_at >= ?) FROM staff WHERE id = ?`,
		time.Date(y, m, d, 0, 0, 0, 0, Beijing).UTC(), staffID).Scan(&name, &top)
	return name, top, err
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
	FolderID      *uint64 // nil when the folder is deleted, as Folder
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
