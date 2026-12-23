// Package kol is the KOL back office: login, profile, folders and their videos (M4), and posts (M5).
package kol

import (
	"context"
	"database/sql"
	"encoding/json"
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

// postRow is a PostRow plus what only the back office shows or sorts by.
type postRow struct {
	discover.PostRow
	EditID     *uint64 // the post's edit row and its status, nil when there is none
	EditStatus *int
	SortTime   time.Time // the last publication, or the creation of a post never published
}

const (
	postSort  = `COALESCE(p.published_at, p.created_at)`
	postQuery = `SELECT ` + discover.PostColumns + `, e.id, e.status, ` + postSort + discover.PostFrom + `LEFT JOIN posts e ON e.edit_of = p.id `
)

func scanPost(sc interface{ Scan(...any) error }) (postRow, error) {
	var p postRow
	var err error
	p.PostRow, err = discover.ScanPost(sc, &p.EditID, &p.EditStatus, &p.SortTime)
	return p, err
}

// postCursor is the sort key of the last post of the previous page.
type postCursor struct {
	SortTime time.Time
	ID       uint64
}

// Posts lists this KOL's posts in every status, the last published first; after is nil on the first page.
func (s *Store) Posts(ctx context.Context, kolID uint64, after *postCursor, limit int) ([]postRow, error) {
	q, args := postQuery+`WHERE p.kol_id = ?`, []any{kolID}
	if after != nil {
		q += ` AND (` + postSort + ` < ? OR (` + postSort + ` = ? AND p.id < ?))`
		args = append(args, after.SortTime, after.SortTime, after.ID)
	}
	rows, err := s.DB.QueryContext(ctx, q+` ORDER BY `+postSort+` DESC, p.id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []postRow{}
	for rows.Next() {
		p, err := scanPost(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Post is one of this KOL's posts. An edit row is not a post: its id is ErrNotFound.
func (s *Store) Post(ctx context.Context, kolID, postID uint64) (postRow, error) {
	return s.post(ctx, s.DB, kolID, postID)
}

func (s *Store) post(ctx context.Context, q queryer, kolID, postID uint64) (postRow, error) {
	p, err := scanPost(q.QueryRowContext(ctx, postQuery+`WHERE p.id = ? AND p.kol_id = ?`, postID, kolID))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

// postContent is what a KOL writes into a post, new or edited.
type postContent struct {
	Text                  string
	MediaType, MediaCount int
}

// CreatePost locks the folder first (concurrency rule 2), so a concurrent folder delete either sees the
// post or has already removed the folder; uk_folder makes a second post of the folder impossible even
// so. A text post has no media to wait for and is published at once; any other starts uploading.
func (s *Store) CreatePost(ctx context.Context, kolID, folderID uint64, c postContent, now time.Time) (postRow, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return postRow{}, err
	}
	defer tx.Rollback()
	if err := s.ownsFolder(ctx, tx, kolID, folderID, "FOR UPDATE"); err != nil {
		return postRow{}, err
	}
	status, published := discover.StatusUploading, (*time.Time)(nil)
	if c.MediaType == media.PostText {
		status, published = discover.StatusPublished, &now
	}
	res, err := tx.ExecContext(ctx,
		`INSERT INTO posts (kol_id, folder_id, text, media_type, media_count, media_sizes, status, published_at, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, kolID, folderID, c.Text, c.MediaType, c.MediaCount, mediaSizes(c.MediaCount, nil), status, published, now)
	var me *mysql.MySQLError
	if errors.As(err, &me) && me.Number == 1062 {
		return postRow{}, ErrFolderHasPost
	}
	if err != nil {
		return postRow{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return postRow{}, err
	}
	p, err := s.post(ctx, tx, kolID, uint64(id))
	if err != nil {
		return p, err
	}
	return p, tx.Commit()
}

// SetHidden switches a post between published (5) and hidden (6) only; published_at stays. The condition sits in the UPDATE, so a post still processing is never touched. The UPDATE
// takes the post's row lock, which a save holds FOR SHARE while it checks the status: no save lands after
// a hide committed.
func (s *Store) SetHidden(ctx context.Context, kolID, postID uint64, hidden bool) (postRow, error) {
	to := discover.StatusPublished
	if hidden {
		to = discover.StatusHidden
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return postRow{}, err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `UPDATE posts SET status = ? WHERE id = ? AND kol_id = ? AND status IN (?, ?)`,
		to, postID, kolID, discover.StatusPublished, discover.StatusHidden)
	if err != nil {
		return postRow{}, err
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

// SetPinned pins a post above the KOL's other pinned posts, or unpins it. A post already pinned keeps its
// place. One UPDATE by primary key; edit rows are never pinned, a replacement carries the pin over.
func (s *Store) SetPinned(ctx context.Context, kolID, postID uint64, pinned bool, now time.Time) (postRow, error) {
	q, args := `UPDATE posts SET pinned_at = 0 WHERE id = ? AND kol_id = ?`, []any{postID, kolID}
	if pinned {
		q = `UPDATE posts SET pinned_at = ? WHERE id = ? AND kol_id = ? AND edit_of IS NULL AND pinned_at = 0`
		args = append([]any{now.UnixMicro()}, args...)
	}
	if _, err := s.DB.ExecContext(ctx, q, args...); err != nil {
		return postRow{}, err
	}
	return s.Post(ctx, kolID, postID)
}

// lockPost starts a transaction holding this KOL's post FOR UPDATE and deletes the post's edit row, if any
// (p.EditID): a new edit takes the place of the one before, and deleting a post ends its edit. The post is
// locked through its folder, the order in which saves and posts.Replace lock too. The edit row is read
// without a lock and only then: a locking read by edit_of would, for a post without an edit row, lock the
// gap where other posts' edit rows are inserted (concurrency rule 4).
func (s *Store) lockPost(ctx context.Context, kolID, postID uint64) (*sql.Tx, postRow, error) {
	p, err := s.Post(ctx, kolID, postID)
	if err != nil {
		return nil, p, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, p, err
	}
	var live uint64
	err = tx.QueryRowContext(ctx, `SELECT id FROM posts WHERE folder_id = ? FOR UPDATE`, p.FolderID).Scan(&live)
	if errors.Is(err, sql.ErrNoRows) || err == nil && live != postID {
		err = ErrNotFound // deleted or replaced since the lookup
	}
	if err == nil {
		p, err = s.post(ctx, tx, kolID, postID)
	}
	if err == nil && p.EditID != nil {
		_, err = tx.ExecContext(ctx, `DELETE FROM posts WHERE id = ?`, *p.EditID)
	}
	if err != nil {
		tx.Rollback()
		return nil, p, err
	}
	return tx, p, nil
}

// lockEditable is lockPost for a post that can be edited: published or hidden.
func (s *Store) lockEditable(ctx context.Context, kolID, postID uint64) (*sql.Tx, postRow, error) {
	tx, p, err := s.lockPost(ctx, kolID, postID)
	if err == nil && p.Status != discover.StatusPublished && p.Status != discover.StatusHidden {
		tx.Rollback()
		err = ErrInvalidState
	}
	return tx, p, err
}

// RepublishPost edits a post whose media stay: the row changes in place and is published as of now. It
// also returns the edit row this ended, nil for none; that row's media are the caller's to delete.
func (s *Store) RepublishPost(ctx context.Context, kolID, postID uint64, text string, now time.Time) (postRow, *uint64, error) {
	tx, old, err := s.lockEditable(ctx, kolID, postID)
	if err != nil {
		return old, nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE posts SET text = ?, status = ?, published_at = ? WHERE id = ?`,
		text, discover.StatusPublished, now, postID); err != nil {
		return old, nil, err
	}
	p, err := s.post(ctx, tx, kolID, postID)
	if err != nil {
		return p, nil, err
	}
	return p, old.EditID, tx.Commit()
}

// mediaSizes is posts.media_sizes of a new row with count files, the first of which are done and have the
// sizes kept. The transcoder fills in the others.
func mediaSizes(count int, kept []json.RawMessage) string {
	sizes := make([]json.RawMessage, count) // nil encodes as null
	copy(sizes, kept)
	b, _ := json.Marshal(sizes) // cannot fail: kept was just decoded from valid JSON
	return string(b)
}

// CreateEdit starts an edit that changes the media: a new row waits for them, as a new post does, while the
// post stays as it is; posts.Replace then puts the row in the post's place. keep lists the post's files that
// stay; they come first in the new row. It returns the new row's id and, as RepublishPost does, the edit row
// this ended.
func (s *Store) CreateEdit(ctx context.Context, kolID, postID uint64, c postContent, keep []int, now time.Time) (uint64, *uint64, error) {
	tx, p, err := s.lockEditable(ctx, kolID, postID)
	if err != nil {
		return 0, nil, err
	}
	defer tx.Rollback()
	var old []json.RawMessage
	if err := json.Unmarshal(p.MediaSizes, &old); err != nil {
		return 0, nil, err
	}
	kept := []json.RawMessage{}
	for _, n := range keep {
		kept = append(kept, old[n])
	}
	res, err := tx.ExecContext(ctx,
		`INSERT INTO posts (kol_id, text, media_type, media_count, media_sizes, status, edit_of, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		kolID, c.Text, c.MediaType, c.MediaCount, mediaSizes(c.MediaCount, kept), discover.StatusUploading, postID, now)
	if err != nil {
		return 0, nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, nil, err
	}
	return uint64(id), p.EditID, tx.Commit()
}

// DropEdit deletes an edit row whose edit could not be carried out. It reports false when the row is gone or
// has become the post after all (the answer of the replacement's commit was lost): its media then stay.
func (s *Store) DropEdit(ctx context.Context, editID uint64) (bool, error) {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM posts WHERE id = ? AND edit_of IS NOT NULL`, editID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// DeletePost removes the post in any status (D8), and with it a running edit, whose row it returns (nil for
// none). The folder and its savers are untouched; for savers it is the same as hiding. A transcode or image
// still in flight finds the row gone at its conditional update and removes what it stored (concurrency
// rule 1).
func (s *Store) DeletePost(ctx context.Context, kolID, postID uint64) (*uint64, error) {
	tx, p, err := s.lockPost(ctx, kolID, postID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM posts WHERE id = ?`, postID); err != nil {
		return nil, err
	}
	return p.EditID, tx.Commit()
}
