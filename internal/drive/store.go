package drive

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
)

// Store reads what users see. Rule 1: they can watch a video that has passed (status 3) while its post is online.
type Store struct{ DB *sql.DB }

// open is the condition for a user to look into a folder and to save it: discover shows its post, or the user has saved it
// before. A folder that is not online is gone for everybody.
const open = `p.online = TRUE AND (p.listed AND NOT k.hide_posts OR EXISTS (SELECT 1 FROM user_saves WHERE user_id = ? AND post_id = p.id))`

func (s *Store) isSaved(ctx context.Context, userID, folderID uint64) (saved bool, err error) {
	err = s.DB.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM user_saves WHERE user_id = ? AND post_id = ?)`, userID, folderID).Scan(&saved)
	return saved, err
}

// Save is U1. It puts the folder first in the user's list; one that is saved already keeps its pin and its seen_at. The
// post stays locked, so that nobody takes it down or hides it in between.
func (s *Store) Save(ctx context.Context, userID, folderID uint64, now time.Time) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var one int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM posts WHERE id = ? FOR SHARE`, folderID).Scan(&one)
	if err == nil {
		err = tx.QueryRowContext(ctx, `SELECT 1 FROM posts p JOIN kols k ON k.id = p.kol_id WHERE p.id = ? AND `+open, folderID, userID).Scan(&one)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return httpx.ErrNotFound
	}
	if err != nil {
		return err
	}
	seen, err := newest(ctx, tx, folderID)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO user_saves (user_id, post_id, saved_at, seen_at) VALUES (?, ?, ?, ?) ON DUPLICATE KEY UPDATE saved_at = ?`,
		userID, folderID, now, seen, now); err != nil {
		return err
	}
	return tx.Commit()
}

// newest is the time of the video in a folder that users could see last (rule 4), 1970 when they can see none.
func newest(ctx context.Context, q interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}, folderID uint64) (time.Time, error) {
	var t sql.NullTime
	err := q.QueryRowContext(ctx, `SELECT MAX(v.ready_at) FROM videos v JOIN posts p ON p.id = v.post_id WHERE v.post_id = ? AND v.status = 3 AND p.online = TRUE`,
		folderID).Scan(&t)
	if !t.Valid {
		t.Time = time.Unix(0, 0).UTC()
	}
	return t.Time, err
}

func (s *Store) Unsave(ctx context.Context, userID, folderID uint64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM user_saves WHERE user_id = ? AND post_id = ?`, userID, folderID)
	return err
}

func (s *Store) SetPinned(ctx context.Context, userID, folderID uint64, pinned bool) error {
	// Asked first: an UPDATE that changes nothing affects no row, whether the save is missing or pinned already.
	saved, err := s.isSaved(ctx, userID, folderID)
	if err == nil && !saved {
		err = httpx.ErrNotFound
	}
	if err == nil {
		_, err = s.DB.ExecContext(ctx, `UPDATE user_saves SET pinned = ? WHERE user_id = ? AND post_id = ?`, pinned, userID, folderID)
	}
	return err
}

type kolRow struct {
	ID        uint64
	Name      string
	AvatarKey *string
}

type savedRow struct {
	FolderID   uint64
	Name       string
	Kol        kolRow
	SavedAt    time.Time
	Pinned     bool
	SeenAt     time.Time
	VideoCount uint64
	HasUpdate  bool
}

// Saves lists newest first by (saved_at, post_id); pinned folders keep their place, the page sorts them. The name is joined
// live, so a rename shows at once (rule 6). The videos are read live too, once per folder and in the same statement,
// through the folder's index: no counter column (data rule 1), no query per folder. A folder whose post is not online is
// left out with its row untouched, so it comes back to its place. after is nil on the first page.
func (s *Store) Saves(ctx context.Context, userID uint64, after *savedRow, limit int) ([]savedRow, error) {
	q := `SELECT s.post_id, p.folder_name, k.id, k.name, k.avatar_key, s.saved_at, s.pinned, s.seen_at, v.playable, COALESCE(v.newest > s.seen_at, FALSE)
		FROM user_saves s JOIN posts p ON p.id = s.post_id JOIN kols k ON k.id = p.kol_id
		JOIN LATERAL (SELECT COUNT(*) playable, MAX(ready_at) newest FROM videos WHERE post_id = s.post_id AND status = 3) v
		WHERE s.user_id = ? AND p.online = TRUE`
	args := []any{userID}
	if after != nil {
		q += ` AND (s.saved_at < ? OR (s.saved_at = ? AND s.post_id < ?))`
		args = append(args, after.SavedAt, after.SavedAt, after.FolderID)
	}
	q += ` ORDER BY s.saved_at DESC, s.post_id DESC LIMIT ?`
	rows, err := s.DB.QueryContext(ctx, q, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []savedRow
	for rows.Next() {
		var r savedRow
		if err := rows.Scan(&r.FolderID, &r.Name, &r.Kol.ID, &r.Kol.Name, &r.Kol.AvatarKey, &r.SavedAt, &r.Pinned, &r.SeenAt,
			&r.VideoCount, &r.HasUpdate); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

type videoRow struct {
	ID          uint64
	Position    uint32
	Title       string
	DurationSec *uint32
	CoverKey    *string
	ReadyAt     time.Time
}

// Open lists the videos of a folder that the user has saved, in the KOL's order, (position, id) ascending; after is the
// last of the previous page. The first page (after is nil) is how the server learns that the user opened the folder (U2):
// what is noted is the newest video there was before the page was read, so one that comes in between is an update next time.
func (s *Store) Open(ctx context.Context, userID, folderID uint64, after *videoRow, limit int) ([]videoRow, error) {
	saved, err := s.isSaved(ctx, userID, folderID)
	if err == nil && !saved {
		err = httpx.ErrNotFound
	}
	var seen time.Time
	if err == nil && after == nil {
		seen, err = newest(ctx, s.DB, folderID)
	}
	if err != nil {
		return nil, err
	}
	first := after == nil
	if first {
		after = &videoRow{}
	}
	rows, err := s.videos(ctx, folderID, after, limit)
	if err == nil && first {
		_, err = s.DB.ExecContext(ctx, `UPDATE user_saves SET seen_at = GREATEST(seen_at, ?) WHERE user_id = ? AND post_id = ?`, seen, userID, folderID)
	}
	return rows, err
}

func (s *Store) videos(ctx context.Context, folderID uint64, after *videoRow, limit int) ([]videoRow, error) {
	r, err := s.DB.QueryContext(ctx, `SELECT v.id, v.position, v.title, v.duration_sec, v.cover_key, v.ready_at FROM videos v JOIN posts p ON p.id = v.post_id
		WHERE v.post_id = ? AND v.status = 3 AND p.online = TRUE AND (v.position > ? OR v.position = ? AND v.id > ?) ORDER BY v.position, v.id LIMIT ?`,
		folderID, after.Position, after.Position, after.ID, limit)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var rows []videoRow
	for r.Next() {
		var v videoRow
		if err := r.Scan(&v.ID, &v.Position, &v.Title, &v.DurationSec, &v.CoverKey, &v.ReadyAt); err != nil {
			return nil, err
		}
		rows = append(rows, v)
	}
	return rows, r.Err()
}

type previewRow struct {
	Kol        kolRow
	VideoCount uint64
	Videos     []videoRow
}

// Preview is what a user sees of a folder before saving it: how many videos there are, and the first limit of them. One
// statement, so that the number and the videos are of the same moment.
func (s *Store) Preview(ctx context.Context, userID, folderID uint64, limit int) (*previewRow, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT k.id, k.name, k.avatar_key, COUNT(v.id) OVER (), v.id, v.title, v.duration_sec, v.cover_key, v.ready_at
		FROM posts p JOIN kols k ON k.id = p.kol_id LEFT JOIN videos v ON v.post_id = p.id AND v.status = 3
		WHERE p.id = ? AND `+open+` ORDER BY v.position, v.id LIMIT ?`, folderID, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var p *previewRow
	for rows.Next() {
		if p == nil {
			p = &previewRow{}
		}
		var v videoRow
		var id *uint64 // nil on the only row of a folder without videos
		var title *string
		var readyAt *time.Time
		if err := rows.Scan(&p.Kol.ID, &p.Kol.Name, &p.Kol.AvatarKey, &p.VideoCount, &id, &title, &v.DurationSec, &v.CoverKey, &readyAt); err != nil {
			return nil, err
		}
		if id != nil {
			v.ID, v.Title, v.ReadyAt = *id, *title, *readyAt
			p.Videos = append(p.Videos, v)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if p == nil {
		return nil, httpx.ErrNotFound
	}
	return p, nil
}

// CanPlay is ErrNotFound unless the user has saved the folder of this video and can see it.
func (s *Store) CanPlay(ctx context.Context, userID, videoID uint64) error {
	var one int
	err := s.DB.QueryRowContext(ctx, `SELECT 1 FROM videos v JOIN posts p ON p.id = v.post_id JOIN user_saves s ON s.post_id = v.post_id AND s.user_id = ?
		WHERE v.id = ? AND v.status = 3 AND p.online = TRUE`, userID, videoID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		err = httpx.ErrNotFound
	}
	return err
}

var errBrokenVideo = errors.New("transcoded video lacks playlist or enc_key")

// Film is what playing a video takes: the stored list of its segments and its sealed key. ErrNotFound unless users can see
// it.
func (s *Store) Film(ctx context.Context, videoID uint64) (playlist string, key []byte, err error) {
	return s.film(ctx, `v.id = ? AND v.status = 3 AND p.online = TRUE`, videoID)
}

// OfficeFilm is Film for a KOL's own videos, and with kolID 0 for the reviewers: whatever is transcoded.
func (s *Store) OfficeFilm(ctx context.Context, kolID, videoID uint64) (playlist string, key []byte, err error) {
	return s.film(ctx, `v.id = ? AND v.status IN (3, 5, 6) AND ? IN (0, v.kol_id)`, videoID, kolID)
}

func (s *Store) film(ctx context.Context, where string, args ...any) (playlist string, key []byte, err error) {
	var p sql.NullString
	err = s.DB.QueryRowContext(ctx, `SELECT v.playlist, v.enc_key FROM videos v JOIN posts p ON p.id = v.post_id WHERE `+where, args...).Scan(&p, &key)
	if errors.Is(err, sql.ErrNoRows) {
		err = httpx.ErrNotFound
	} else if err == nil && (!p.Valid || key == nil) {
		err = errBrokenVideo
	}
	return p.String, key, err
}
