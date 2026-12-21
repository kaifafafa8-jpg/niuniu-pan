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
	saveAdded
	saveAlready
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

// Save checks "already saved" before the post status, so a saver still gets already_saved after the
// post is hidden. The folder row is read FOR SHARE so a concurrent folder delete (FOR UPDATE, then
// delete its saves) cannot interleave and leave a save pointing at nothing. The post row is share-locked
// too, on purpose: a concurrent hide waits, so a save never lands after the post stopped being savable.
func (s *Store) Save(ctx context.Context, userID, folderID uint64, now time.Time) (saveResult, error) {
	if ok, err := s.isSaved(ctx, userID, folderID); err != nil {
		return 0, err
	} else if ok {
		return saveAlready, nil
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
	// A concurrent save of the same pair lands here too; the primary key turns it into a no-op.
	res, err := tx.ExecContext(ctx,
		`INSERT INTO user_saves (user_id, folder_id, created_at) VALUES (?, ?, ?)
		 ON DUPLICATE KEY UPDATE user_id = user_id`, userID, folderID, now)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	if n == 0 {
		return saveAlready, nil
	}
	return saveAdded, nil
}

func (s *Store) Unsave(ctx context.Context, userID, folderID uint64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM user_saves WHERE user_id = ? AND folder_id = ?`, userID, folderID)
	return err
}

type savedRow struct {
	FolderID   uint64
	Name       string
	KolID      uint64
	KolName    string
	AvatarKey  *string
	SavedAt    time.Time
	VideoCount uint64
}

// Saves lists newest first by (created_at, folder_id). The name is joined live, so a KOL rename shows
// at once (rule 6). video_count counts playable videos live in the same statement, from the index
// (folder_id, status, ...): no counter column (data rule 1), no query per folder. after is nil on the
// first page.
func (s *Store) Saves(ctx context.Context, userID uint64, after *savedRow, limit int) ([]savedRow, error) {
	q := `SELECT s.folder_id, f.name, k.id, k.name, k.avatar_key, s.created_at,
			(SELECT COUNT(*) FROM videos v WHERE v.folder_id = s.folder_id AND v.status = ?)
		FROM user_saves s JOIN folders f ON f.id = s.folder_id JOIN kols k ON k.id = f.kol_id
		WHERE s.user_id = ?`
	args := []any{videoPlayable, userID}
	if after != nil {
		q += ` AND (s.created_at < ? OR (s.created_at = ? AND s.folder_id < ?))`
		args = append(args, after.SavedAt, after.SavedAt, after.FolderID)
	}
	q += ` ORDER BY s.created_at DESC, s.folder_id DESC LIMIT ?`
	rows, err := s.DB.QueryContext(ctx, q, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []savedRow
	for rows.Next() {
		var r savedRow
		if err := rows.Scan(&r.FolderID, &r.Name, &r.KolID, &r.KolName, &r.AvatarKey, &r.SavedAt, &r.VideoCount); err != nil {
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
}

// Videos lists playable videos of a folder the user saved in the KOL's order, (position, id) ascending,
// read live (rules 10, 11); after is the last (position, id) of the previous page, zero on the first.
// ok is false when the user has not saved the folder.
func (s *Store) Videos(ctx context.Context, userID, folderID uint64, after videoRow, limit int) (rows []videoRow, ok bool, err error) {
	if ok, err = s.isSaved(ctx, userID, folderID); err != nil || !ok {
		return nil, ok, err
	}
	r, err := s.DB.QueryContext(ctx,
		`SELECT id, position, title, duration_sec, cover_key FROM videos
		 WHERE folder_id = ? AND status = ? AND (position > ? OR position = ? AND id > ?) ORDER BY position, id LIMIT ?`,
		folderID, videoPlayable, after.Position, after.Position, after.ID, limit)
	if err != nil {
		return nil, false, err
	}
	defer r.Close()
	for r.Next() {
		var v videoRow
		if err := r.Scan(&v.ID, &v.Position, &v.Title, &v.DurationSec, &v.CoverKey); err != nil {
			return nil, false, err
		}
		rows = append(rows, v)
	}
	return rows, true, r.Err()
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
