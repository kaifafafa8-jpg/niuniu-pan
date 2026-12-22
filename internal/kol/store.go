// Package kol is the KOL back office: login, profile, folders and their videos (M4), and posts (M5).
package kol

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/bcrypt"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/discover"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
)

const bcryptCost = 12

var (
	ErrNotFound      = errors.New("kol not found")
	ErrAccountExists = errors.New("account already exists")
)

type Store struct{ DB *sql.DB }

// HashPassword is bcrypt at the contract's cost; bcrypt itself rejects passwords over 72 bytes.
func HashPassword(password string) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	return string(h), err
}

func (s *Store) Create(ctx context.Context, account, name, passwordHash string, fansBase uint32, now time.Time) (uint64, error) {
	res, err := s.DB.ExecContext(ctx,
		`INSERT INTO kols (account, password_hash, name, fans_base, created_at) VALUES (?, ?, ?, ?, ?)`,
		account, passwordHash, name, fansBase, now.UTC().Truncate(time.Second))
	var me *mysql.MySQLError
	if errors.As(err, &me) && me.Number == 1062 {
		return 0, ErrAccountExists
	}
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	return uint64(id), err
}

// SetPassword also clears the login token, so the current session ends at once.
func (s *Store) SetPassword(ctx context.Context, id uint64, passwordHash string) error {
	return s.updateOne(ctx, id, `UPDATE kols SET password_hash = ?, token_hash = NULL WHERE id = ?`, passwordHash, id)
}

func (s *Store) SetFansBase(ctx context.Context, id uint64, fansBase uint32) error {
	return s.updateOne(ctx, id, `UPDATE kols SET fans_base = ? WHERE id = ?`, fansBase, id)
}

// updateOne reports ErrNotFound for a missing id; 0 affected rows alone may just mean "unchanged".
func (s *Store) updateOne(ctx context.Context, id uint64, query string, args ...any) error {
	res, err := s.DB.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return err
	}
	var one int
	err = s.DB.QueryRowContext(ctx, `SELECT 1 FROM kols WHERE id = ?`, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// videoUploading is status 1 of table videos: created, waiting for its file.
const videoUploading = 1

// Credentials returns the id and bcrypt hash for an account; ErrNotFound when there is no such account.
func (s *Store) Credentials(ctx context.Context, account string) (uint64, string, error) {
	var id uint64
	var hash string
	err := s.DB.QueryRowContext(ctx, `SELECT id, password_hash FROM kols WHERE account = ?`, account).Scan(&id, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", ErrNotFound
	}
	return id, hash, err
}

// SetToken replaces the login token, which ends any other session of this KOL (D5).
func (s *Store) SetToken(ctx context.Context, id uint64, tokenHash []byte) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE kols SET token_hash = ? WHERE id = ?`, tokenHash, id)
	return err
}

func (s *Store) ByToken(ctx context.Context, tokenHash []byte) (uint64, error) {
	var id uint64
	err := s.DB.QueryRowContext(ctx, `SELECT id FROM kols WHERE token_hash = ?`, tokenHash).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

type profile struct {
	ID             uint64
	Account, Name  string
	Bio            string
	AvatarKey      *string
	FansBase, Fans uint64
}

// Profile counts follows live: there is no counter column to drift (data rule 1).
func (s *Store) Profile(ctx context.Context, id uint64) (*profile, error) {
	var p profile
	err := s.DB.QueryRowContext(ctx,
		`SELECT id, account, name, bio, avatar_key, fans_base, fans_base + (SELECT COUNT(*) FROM follows WHERE kol_id = k.id)
		 FROM kols k WHERE id = ?`, id).Scan(&p.ID, &p.Account, &p.Name, &p.Bio, &p.AvatarKey, &p.FansBase, &p.Fans)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &p, err
}

// UpdateProfile sets the fields that are not nil.
func (s *Store) UpdateProfile(ctx context.Context, id uint64, name, bio *string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE kols SET name = COALESCE(?, name), bio = COALESCE(?, bio) WHERE id = ?`, name, bio, id)
	return err
}

type folderRow struct {
	ID        uint64
	Name      string
	PostID    *uint64
	CreatedAt time.Time
}

// Folders lists this KOL's folders by id descending; beforeID 0 means the first page.
func (s *Store) Folders(ctx context.Context, kolID, beforeID uint64, limit int) ([]folderRow, error) {
	if beforeID == 0 {
		beforeID = 1<<64 - 1
	}
	rows, err := s.DB.QueryContext(ctx,
		`SELECT f.id, f.name, p.id, f.created_at FROM folders f LEFT JOIN posts p ON p.folder_id = f.id
		 WHERE f.kol_id = ? AND f.id < ? ORDER BY f.id DESC LIMIT ?`, kolID, beforeID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []folderRow
	for rows.Next() {
		var f folderRow
		if err := rows.Scan(&f.ID, &f.Name, &f.PostID, &f.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Store) CreateFolder(ctx context.Context, kolID uint64, name string, now time.Time) (uint64, error) {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO folders (kol_id, name, created_at) VALUES (?, ?, ?)`, kolID, name, now)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	return uint64(id), err
}

// RenameFolder reports ErrNotFound when the folder does not exist or is not this KOL's.
func (s *Store) RenameFolder(ctx context.Context, kolID, folderID uint64, name string) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE folders SET name = ? WHERE id = ? AND kol_id = ?`, name, folderID, kolID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return err
	}
	return s.ownsFolder(ctx, s.DB, kolID, folderID, "") // 0 rows may only mean "same name"
}

type queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// ownsFolder is the ownership check; lock is "" or a locking clause such as "FOR UPDATE".
func (s *Store) ownsFolder(ctx context.Context, q queryer, kolID, folderID uint64, lock string) error {
	var one int
	err := q.QueryRowContext(ctx, `SELECT 1 FROM folders WHERE id = ? AND kol_id = ? `+lock, folderID, kolID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

var ErrFolderHasPost = errors.New("folder has a post")

// DeleteFolder refuses a folder with a post (D1); otherwise it deletes the folder, its videos and every
// save of it in one transaction (data rule 3). The folder row is locked first, as video creation and
// posting do, so neither can slip in between the check and the delete. It returns the deleted video ids
// so their objects can be removed after commit.
func (s *Store) DeleteFolder(ctx context.Context, kolID, folderID uint64) ([]uint64, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := s.ownsFolder(ctx, tx, kolID, folderID, "FOR UPDATE"); err != nil {
		return nil, err
	}
	var one int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM posts WHERE folder_id = ?`, folderID).Scan(&one)
	if err == nil {
		return nil, ErrFolderHasPost
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id FROM videos WHERE folder_id = ? FOR UPDATE`, folderID)
	if err != nil {
		return nil, err
	}
	var videoIDs []uint64
	for rows.Next() {
		var id uint64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		videoIDs = append(videoIDs, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, q := range []string{
		`DELETE FROM videos WHERE folder_id = ?`,
		`DELETE FROM user_saves WHERE folder_id = ?`,
		`DELETE FROM folders WHERE id = ?`,
	} {
		if _, err := tx.ExecContext(ctx, q, folderID); err != nil {
			return nil, err
		}
	}
	return videoIDs, tx.Commit()
}

type videoRow struct {
	ID          uint64
	Position    uint32
	Title       string
	DurationSec *uint32
	Status      int
	SizeBytes   uint64
	CoverKey    *string
	CreatedAt   time.Time
}

const videoColumns = `v.id, v.position, v.title, v.duration_sec, v.status, v.size_bytes, v.cover_key, v.created_at`

func scanVideo(sc interface{ Scan(...any) error }) (videoRow, error) {
	var v videoRow
	err := sc.Scan(&v.ID, &v.Position, &v.Title, &v.DurationSec, &v.Status, &v.SizeBytes, &v.CoverKey, &v.CreatedAt)
	return v, err
}

// videoCursor is the sort key of a folder's video list: (position, id), both ascending.
type videoCursor struct {
	Position uint32
	ID       uint64
}

// FolderVideos lists every video of the folder, any status, in the KOL's order; after is the last
// (position, id) of the previous page, zero on the first.
func (s *Store) FolderVideos(ctx context.Context, kolID, folderID uint64, after videoCursor, limit int) ([]videoRow, error) {
	if err := s.ownsFolder(ctx, s.DB, kolID, folderID, ""); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx,
		`SELECT `+videoColumns+` FROM videos v WHERE v.folder_id = ? AND (v.position > ? OR v.position = ? AND v.id > ?)
		 ORDER BY v.position, v.id LIMIT ?`,
		folderID, after.Position, after.Position, after.ID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []videoRow{}
	for rows.Next() {
		v, err := scanVideo(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// CreateVideo inserts an uploading video at the end of the folder. The folder is locked first, so a
// concurrent folder delete cannot leave the new row pointing at nothing, and two creates cannot take
// the same position (concurrency rule 2).
func (s *Store) CreateVideo(ctx context.Context, kolID, folderID uint64, title string, size uint64, now time.Time) (videoRow, error) {
	v := videoRow{Title: title, Status: videoUploading, SizeBytes: size, CreatedAt: now}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return v, err
	}
	defer tx.Rollback()
	if err := s.ownsFolder(ctx, tx, kolID, folderID, "FOR UPDATE"); err != nil {
		return v, err
	}
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(position), 0) + 1 FROM videos WHERE folder_id = ?`, folderID).Scan(&v.Position)
	if err != nil {
		return v, err
	}
	res, err := tx.ExecContext(ctx,
		`INSERT INTO videos (folder_id, position, title, status, size_bytes, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		folderID, v.Position, title, videoUploading, size, now)
	if err != nil {
		return v, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return v, err
	}
	v.ID = uint64(id)
	return v, tx.Commit()
}

// lockVideoFolder starts a transaction holding this KOL's folder of the video FOR UPDATE. Folder first,
// then video, is the order DeleteFolder and CreateVideo lock in, so no two of them can deadlock.
func (s *Store) lockVideoFolder(ctx context.Context, kolID, videoID uint64) (*sql.Tx, uint64, error) {
	var folderID uint64
	err := s.DB.QueryRowContext(ctx,
		`SELECT v.folder_id FROM videos v JOIN folders f ON f.id = v.folder_id WHERE v.id = ? AND f.kol_id = ?`,
		videoID, kolID).Scan(&folderID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, err
	}
	if err := s.ownsFolder(ctx, tx, kolID, folderID, "FOR UPDATE"); err != nil {
		tx.Rollback()
		return nil, 0, err
	}
	return tx, folderID, nil
}

// RenameVideo sets the title of one of this KOL's videos and returns the row.
func (s *Store) RenameVideo(ctx context.Context, kolID, videoID uint64, title string) (videoRow, error) {
	tx, folderID, err := s.lockVideoFolder(ctx, kolID, videoID)
	if err != nil {
		return videoRow{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE videos SET title = ? WHERE id = ? AND folder_id = ?`, title, videoID, folderID); err != nil {
		return videoRow{}, err
	}
	v, err := scanVideo(tx.QueryRowContext(ctx,
		`SELECT `+videoColumns+` FROM videos v WHERE v.id = ? AND v.folder_id = ?`, videoID, folderID))
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound // deleted between the lookup and the lock
	}
	if err != nil {
		return v, err
	}
	return v, tx.Commit()
}

// DeleteVideo removes one of this KOL's videos in any status. A transcode still running finds the row
// gone at its conditional update and removes what it uploaded (concurrency rule 1).
func (s *Store) DeleteVideo(ctx context.Context, kolID, videoID uint64) error {
	tx, folderID, err := s.lockVideoFolder(ctx, kolID, videoID)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `DELETE FROM videos WHERE id = ? AND folder_id = ?`, videoID, folderID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		if err == nil {
			err = ErrNotFound
		}
		return err
	}
	return tx.Commit()
}

var ErrInvalidState = errors.New("status or content does not allow this")

// SetVideoOrder stores the KOL's order of a folder: ids must be exactly the folder's videos, in any status,
// each once; otherwise the list on the KOL's screen is stale and nothing changes (ErrInvalidState). The
// folder lock keeps the set fixed meanwhile, since creating and deleting a video take it too, so the
// videos are read without locks and then locked one by one through the primary key: only this folder's
// rows, no gaps (concurrency rule 2). Locking them through the folder index took them in position order
// with gap locks into the next folder, and deadlocked with the next folder's reorder and the daily expiry.
func (s *Store) SetVideoOrder(ctx context.Context, kolID, folderID uint64, ids []uint64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := s.ownsFolder(ctx, tx, kolID, folderID, "FOR UPDATE"); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id FROM videos WHERE folder_id = ?`, folderID)
	if err != nil {
		return err
	}
	current := map[uint64]bool{}
	for rows.Next() {
		var id uint64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		current[id] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(ids) != len(current) {
		return ErrInvalidState
	}
	for _, id := range ids {
		if !current[id] {
			return ErrInvalidState
		}
		delete(current, id) // a duplicate is then missing the second time
	}
	if len(ids) == 0 {
		return nil
	}
	// FIELD gives each id its 1-based place in the list, all in one statement. FORCE INDEX: when the folder
	// holds a good part of a small table, MySQL would rather scan the whole primary key and lock every row
	// of every folder. No folder_id condition either: the ids are the folder's.
	args := []any{}
	for _, id := range ids {
		args = append(args, id)
	}
	list := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	_, err = tx.ExecContext(ctx, `UPDATE videos FORCE INDEX (PRIMARY) SET position = FIELD(id, `+list+`) WHERE id IN (`+list+`)`,
		append(args, args...)...)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// OwnsVideo reports ErrNotFound unless the video is in one of this KOL's folders.
func (s *Store) OwnsVideo(ctx context.Context, kolID, videoID uint64) error {
	var one int
	err := s.DB.QueryRowContext(ctx,
		`SELECT 1 FROM videos v JOIN folders f ON f.id = v.folder_id WHERE v.id = ? AND f.kol_id = ?`, videoID, kolID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// Posts lists this KOL's posts in every status by id descending; beforeID 0 means the first page.
func (s *Store) Posts(ctx context.Context, kolID, beforeID uint64, limit int) ([]discover.PostRow, error) {
	if beforeID == 0 {
		beforeID = 1<<64 - 1
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+discover.PostColumns+discover.PostFrom+
		`WHERE p.kol_id = ? AND p.id < ? ORDER BY p.id DESC LIMIT ?`, kolID, beforeID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []discover.PostRow{}
	for rows.Next() {
		p, err := discover.ScanPost(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) post(ctx context.Context, q queryer, kolID, postID uint64) (discover.PostRow, error) {
	p, err := discover.ScanPost(q.QueryRowContext(ctx, `SELECT `+discover.PostColumns+discover.PostFrom+
		`WHERE p.id = ? AND p.kol_id = ?`, postID, kolID))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

type newPost struct {
	FolderID              uint64
	Text                  string
	MediaType, MediaCount int
}

// CreatePost locks the folder first (concurrency rule 2), so a concurrent folder delete either sees the
// post or has already removed the folder; uk_folder makes a second post of the folder impossible even
// so. A text post has no media to wait for and is published at once; any other starts uploading.
func (s *Store) CreatePost(ctx context.Context, kolID uint64, np newPost, now time.Time) (discover.PostRow, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return discover.PostRow{}, err
	}
	defer tx.Rollback()
	if err := s.ownsFolder(ctx, tx, kolID, np.FolderID, "FOR UPDATE"); err != nil {
		return discover.PostRow{}, err
	}
	status, published := discover.StatusUploading, (*time.Time)(nil)
	if np.MediaType == media.PostText {
		status, published = discover.StatusPublished, &now
	}
	res, err := tx.ExecContext(ctx,
		`INSERT INTO posts (kol_id, folder_id, text, media_type, media_count, status, published_at, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, kolID, np.FolderID, np.Text, np.MediaType, np.MediaCount, status, published, now)
	var me *mysql.MySQLError
	if errors.As(err, &me) && me.Number == 1062 {
		return discover.PostRow{}, ErrFolderHasPost
	}
	if err != nil {
		return discover.PostRow{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return discover.PostRow{}, err
	}
	p, err := s.post(ctx, tx, kolID, uint64(id))
	if err != nil {
		return p, err
	}
	return p, tx.Commit()
}

// SetHidden switches a post between published (5) and hidden (6) only; published_at keeps the first
// publication. The condition sits in the UPDATE, so a post still processing is never touched. The UPDATE
// takes the post's row lock, which a save holds FOR SHARE while it checks the status: no save lands after
// a hide committed.
func (s *Store) SetHidden(ctx context.Context, kolID, postID uint64, hidden bool) (discover.PostRow, error) {
	to := discover.StatusPublished
	if hidden {
		to = discover.StatusHidden
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return discover.PostRow{}, err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `UPDATE posts SET status = ? WHERE id = ? AND kol_id = ? AND status IN (?, ?)`,
		to, postID, kolID, discover.StatusPublished, discover.StatusHidden)
	if err != nil {
		return discover.PostRow{}, err
	}
	// Read back inside the transaction, which still holds the row lock the UPDATE took: a concurrent
	// opposite toggle cannot slip in between and turn this success into INVALID_STATE.
	p, err := s.post(ctx, tx, kolID, postID)
	if err == nil && p.Status != to {
		err = ErrInvalidState
	}
	if err != nil {
		return p, err
	}
	return p, tx.Commit()
}

// DeletePost removes the post in any status (D8). The folder and its savers are untouched; for savers it
// is the same as hiding. A transcode or image still in flight finds the row gone at its conditional
// update and removes what it stored (concurrency rule 1).
func (s *Store) DeletePost(ctx context.Context, kolID, postID uint64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM posts WHERE id = ? AND kol_id = ?`, postID, kolID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 1 {
		return err
	}
	return ErrNotFound
}
