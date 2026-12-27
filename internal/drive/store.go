package drive

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

const (
	postPublished = 5
	videoPlayable = 3
)

type saveResult int

const (
	saveNotFound   saveResult = iota
	saveNotSavable            // the folder exists but its post is missing or not published
	saveDone
)

type Store struct{ DB *sql.DB }

// isSaved needs no join: deleting a folder deletes its saves in the same transaction (data rule 3).
func (s *Store) isSaved(ctx context.Context, userID, folderID uint64) (bool, error) {
	var one int
	err := s.DB.QueryRowContext(ctx,
		`SELECT 1 FROM user_saves WHERE user_id = ? AND folder_id = ?`, userID, folderID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// Save puts the folder first in the user's list. A folder already saved only gets a new saved_at: its pin and
// seen_at stay. That is checked before the post status, so a saver can save again after the post is hidden.
// For a new save the folder row is read FOR SHARE so a concurrent folder delete (FOR UPDATE, then delete its
// saves) cannot interleave and leave a save pointing at nothing. The post row is share-locked too, on
// purpose: a concurrent hide waits, so a save never lands after the post stopped being savable.
func (s *Store) Save(ctx context.Context, userID, folderID uint64, now time.Time) (saveResult, error) {
	saved, err := s.isSaved(ctx, userID, folderID)
	if err != nil {
		return 0, err
	}
	if saved {
		_, err := s.DB.ExecContext(ctx,
			`UPDATE user_saves SET saved_at = ? WHERE user_id = ? AND folder_id = ?`, now, userID, folderID)
		return saveDone, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var postStatus sql.NullInt64
	err = tx.QueryRowContext(ctx,
		`SELECT p.status FROM folders f LEFT JOIN posts p ON p.folder_id = f.id WHERE f.id = ? FOR SHARE`,
		folderID).Scan(&postStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return saveNotFound, nil
	}
	if err != nil {
		return 0, err
	}
	if postStatus.Int64 != postPublished {
		return saveNotSavable, nil
	}
	// A concurrent save of the same pair lands here too; it then counts as the repeated one.
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO user_saves (user_id, folder_id, saved_at, seen_at) VALUES (?, ?, ?, ?)
		 ON DUPLICATE KEY UPDATE saved_at = ?`, userID, folderID, now, now, now); err != nil {
		return 0, err
	}
	return saveDone, tx.Commit()
}

func (s *Store) Unsave(ctx context.Context, userID, folderID uint64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM user_saves WHERE user_id = ? AND folder_id = ?`, userID, folderID)
	return err
}

// SetPinned reports false when the user has not saved the folder.
func (s *Store) SetPinned(ctx context.Context, userID, folderID uint64, pinned bool) (bool, error) {
	// Asked first: an UPDATE that changes nothing affects no row, whether the save is missing or pinned already.
	if ok, err := s.isSaved(ctx, userID, folderID); err != nil || !ok {
		return false, err
	}
	_, err := s.DB.ExecContext(ctx,
		`UPDATE user_saves SET pinned = ? WHERE user_id = ? AND folder_id = ?`, pinned, userID, folderID)
	return true, err
}

// MarkSeen notes that the user opened the folder; a folder that is not saved is left alone.
func (s *Store) MarkSeen(ctx context.Context, userID, folderID uint64, now time.Time) error {
	_, err := s.DB.ExecContext(ctx,
		`UPDATE user_saves SET seen_at = ? WHERE user_id = ? AND folder_id = ?`, now, userID, folderID)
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

// Saves lists newest first by (saved_at, folder_id); pinned folders keep their place, the page sorts them. The
// name is joined live, so a KOL rename shows at once (rule 6). The videos are read live too, once per folder and
// in the same statement, through the folder's index: no counter column (data rule 1), no query per folder.
// A folder that was taken down is left out, with its row untouched, so it comes back to its place: what tells is a
// video that was playable once and waits for review again. after is nil on the first page.
func (s *Store) Saves(ctx context.Context, userID uint64, after *savedRow, limit int) ([]savedRow, error) {
	q := `SELECT s.folder_id, f.name, k.id, k.name, k.avatar_key, s.saved_at, s.pinned, s.seen_at,
			v.playable, COALESCE(v.newest > s.seen_at, FALSE)
		FROM user_saves s JOIN folders f ON f.id = s.folder_id JOIN kols k ON k.id = f.kol_id
		JOIN LATERAL (SELECT COALESCE(SUM(status = 3), 0) playable, MAX(IF(status = 3, ready_at, NULL)) newest,
				COALESCE(SUM(status = 5 AND ready_at IS NOT NULL), 0) down FROM videos WHERE folder_id = s.folder_id) v
		WHERE s.user_id = ? AND v.down = 0`
	args := []any{userID}
	if after != nil {
		q += ` AND (s.saved_at < ? OR (s.saved_at = ? AND s.folder_id < ?))`
		args = append(args, after.SavedAt, after.SavedAt, after.FolderID)
	}
	q += ` ORDER BY s.saved_at DESC, s.folder_id DESC LIMIT ?`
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

// Videos lists playable videos of a folder the user saved; see playableVideos. ok is false when the user has
// not saved the folder.
func (s *Store) Videos(ctx context.Context, userID, folderID uint64, after videoRow, limit int) (rows []videoRow, ok bool, err error) {
	if ok, err = s.isSaved(ctx, userID, folderID); err != nil || !ok {
		return nil, ok, err
	}
	rows, err = s.playableVideos(ctx, folderID, after, limit)
	return rows, true, err
}

// playableVideos lists a folder's playable videos in the KOL's order, (position, id) ascending, read live
// (rules 10, 11); after is the last (position, id) of the previous page, zero on the first.
func (s *Store) playableVideos(ctx context.Context, folderID uint64, after videoRow, limit int) ([]videoRow, error) {
	r, err := s.DB.QueryContext(ctx,
		`SELECT id, position, title, duration_sec, cover_key, ready_at FROM videos
		 WHERE folder_id = ? AND status = ? AND (position > ? OR position = ? AND id > ?) ORDER BY position, id LIMIT ?`,
		folderID, videoPlayable, after.Position, after.Position, after.ID, limit)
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

// Preview is what a user sees of a folder before saving it: the count of its playable videos and the first
// limit of them. It is nil for a folder this user could not save: its post is not published, and the user
// has not saved the folder before.
func (s *Store) Preview(ctx context.Context, userID, folderID uint64, limit int) (*previewRow, error) {
	var p previewRow
	err := s.DB.QueryRowContext(ctx,
		`SELECT k.id, k.name, k.avatar_key, (SELECT COUNT(*) FROM videos v WHERE v.folder_id = f.id AND v.status = ?)
		 FROM folders f JOIN kols k ON k.id = f.kol_id LEFT JOIN posts p ON p.folder_id = f.id
		 WHERE f.id = ? AND (p.status = ? OR EXISTS (SELECT 1 FROM user_saves s WHERE s.user_id = ? AND s.folder_id = f.id))`,
		videoPlayable, folderID, postPublished, userID).Scan(&p.Kol.ID, &p.Kol.Name, &p.Kol.AvatarKey, &p.VideoCount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p.Videos, err = s.playableVideos(ctx, folderID, videoRow{}, limit)
	return &p, err
}

// SavedPlayableVideo reports whether the video is playable and in a folder this user saved.
func (s *Store) SavedPlayableVideo(ctx context.Context, userID, videoID uint64) (bool, error) {
	var one int
	err := s.DB.QueryRowContext(ctx,
		`SELECT 1 FROM videos v JOIN user_saves s ON s.folder_id = v.folder_id AND s.user_id = ?
		 WHERE v.id = ? AND v.status = ?`, userID, videoID, videoPlayable).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

var errBrokenVideo = errors.New("playable video lacks playlist or enc_key")

// Playlist is the stored segment list of a playable video, nil when no playable video has that id.
func (s *Store) Playlist(ctx context.Context, videoID uint64) (*string, error) {
	var p sql.NullString
	if found, err := s.playableColumn(ctx, "playlist", videoID, &p); !found || err != nil {
		return nil, err
	}
	if !p.Valid {
		return nil, errBrokenVideo
	}
	return &p.String, nil
}

// EncKey is the sealed content key of a playable video, nil when no playable video has that id.
func (s *Store) EncKey(ctx context.Context, videoID uint64) ([]byte, error) {
	var k []byte
	if found, err := s.playableColumn(ctx, "enc_key", videoID, &k); !found || err != nil {
		return nil, err
	}
	if k == nil {
		return nil, errBrokenVideo
	}
	return k, nil
}

// playableColumn reads one column of a playable video. A status-3 row with that column NULL is a broken
// transcode, so the callers turn it into an internal error (logged) rather than NOT_FOUND.
func (s *Store) playableColumn(ctx context.Context, column string, videoID uint64, dest any) (bool, error) {
	err := s.DB.QueryRowContext(ctx,
		`SELECT `+column+` FROM videos WHERE id = ? AND status = ?`, videoID, videoPlayable).Scan(dest)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}
