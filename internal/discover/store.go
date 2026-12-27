// Package discover is M5 on the discover domain: the public feed, KOL pages and follows.
package discover

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Post statuses (contract table posts).
const (
	StatusUploading  = 1
	StatusProcessing = 2
	StatusFailed     = 3
	StatusWaiting    = 4 // for its verdict
	StatusPublished  = 5
	StatusHidden     = 6 // by its KOL
	StatusRefused    = 7 // turned down, or taken down later
	StatusStopped    = 8 // hidden along with its KOL's account
)

var ErrNotFound = errors.New("not found")

// PostRow is one post with what its JSON needs from kols and folders. The KOL back office reads the same
// shape, so the columns and the scan live here once.
type PostRow struct {
	ID, KolID, FolderID   uint64
	KolName, FolderName   string
	AvatarKey             *string
	Text                  string
	MediaType, MediaCount int
	Status                int
	PublishedAt, RankAt   *time.Time // nil unless the post is online (5, 6, 8)
	PinnedAt              uint64     // Unix microseconds, 0 when not pinned
	MediaSizes            json.RawMessage
}

// PostColumns and PostFrom select a PostRow from posts p joined to its KOL k and folder f. The join leaves
// out the edit rows (posts.edit_of): they have no folder.
const (
	PostColumns = `p.id, p.kol_id, k.name, k.avatar_key, p.folder_id, f.name, p.text, p.media_type, p.media_count, p.status, p.published_at, p.rank_at, p.pinned_at, p.media_sizes`
	PostFrom    = ` FROM posts p JOIN kols k ON k.id = p.kol_id JOIN folders f ON f.id = p.folder_id `
)

// ScanPost reads PostColumns; extra are the destinations of columns selected after them.
func ScanPost(sc interface{ Scan(...any) error }, extra ...any) (PostRow, error) {
	var p PostRow
	err := sc.Scan(append([]any{&p.ID, &p.KolID, &p.KolName, &p.AvatarKey, &p.FolderID, &p.FolderName, &p.Text,
		&p.MediaType, &p.MediaCount, &p.Status, &p.PublishedAt, &p.RankAt, &p.PinnedAt, &p.MediaSizes}, extra...)...)
	return p, err
}

type Store struct{ DB *sql.DB }

// feedCursor is the sort key of the last post of the previous page. PinnedAt counts only in one KOL's feed; At is
// rank_at in the feed of everyone, published_at in the others.
type feedCursor struct {
	PinnedAt uint64
	At       time.Time
	ID       uint64
}

// newest is the order of a feed, olderPost the condition for posts after an (At, id) cursor. The OR form (not a
// row comparison) lets MySQL range-scan idx_feed / idx_kol_feed.
const (
	newest    = `p.published_at DESC, p.id DESC`
	olderPost = `(p.published_at < ? OR (p.published_at = ? AND p.id < ?))`
)

// Feed lists published posts: everyone's by rank_at, which is the publish time plus what the grade is worth, one KOL's
// newest first. That one starts with the KOL's pinned posts, the last pinned on top; pinned or not, they are in one
// order, which is idx_kol_feed read backwards.
func (s *Store) Feed(ctx context.Context, kolID uint64, after *feedCursor, limit int) ([]PostRow, error) {
	from := `posts p WHERE p.status = ?`
	args := []any{StatusPublished}
	order, older := `p.rank_at DESC, p.id DESC`, `(p.rank_at < ? OR (p.rank_at = ? AND p.id < ?))`
	if kolID != 0 {
		from += ` AND p.kol_id = ?`
		args = append(args, kolID)
		order, older = `p.pinned_at DESC, `+newest, `(p.pinned_at < ? OR (p.pinned_at = ? AND `+olderPost+`))`
	}
	if after != nil {
		if kolID != 0 {
			args = append(args, after.PinnedAt, after.PinnedAt)
		}
		from += ` AND ` + older
		args = append(args, after.At, after.At, after.ID)
	}
	return s.page(ctx, from, order, args, limit)
}

// FollowingFeed lists published posts of the KOLs the user follows, newest first. STRAIGHT_JOIN: for a user who
// follows many, MySQL would rather read the posts of everyone, newest first, down to where the page starts.
func (s *Store) FollowingFeed(ctx context.Context, userID uint64, after *feedCursor, limit int) ([]PostRow, error) {
	from := `follows fo STRAIGHT_JOIN posts p ON p.kol_id = fo.kol_id WHERE fo.user_id = ? AND p.status = ?`
	args := []any{userID, StatusPublished}
	if after != nil {
		from += ` AND ` + olderPost
		args = append(args, after.At, after.At, after.ID)
	}
	return s.page(ctx, from, newest, args, limit)
}

// page reads one page of a feed. Its ids are picked first, in an index alone. Joined in the same step, MySQL
// reads and sorts every published post when there are few KOLs, or for a user who follows many.
func (s *Store) page(ctx context.Context, from, order string, args []any, limit int) ([]PostRow, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+PostColumns+PostFrom+
		`JOIN (SELECT p.id FROM `+from+` ORDER BY `+order+` LIMIT ?) page ON page.id = p.id ORDER BY `+order, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PostRow{}
	for rows.Next() {
		p, err := ScanPost(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

type followRow struct {
	ID        uint64
	Name      string
	AvatarKey *string
	HasNew    bool
}

// Follows lists every KOL the user follows, the last followed first. It is not paged: the page needs all of
// them to draw each follow button, and there are only as many as KOLs were created by hand. New is a post that passed
// since the user last opened the KOL's page, and is there now: it goes by the verdict, because the publish time may be
// from before that visit. It has to be the first verdict on the post, or on one that was turned down before: not on an
// edit, on videos added, or on the same folder posted once more (contract table verdicts).
func (s *Store) Follows(ctx context.Context, userID uint64) ([]followRow, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT k.id, k.name, k.avatar_key, EXISTS (SELECT 1 FROM verdicts v JOIN posts p ON p.folder_id = v.folder_id
				WHERE v.kol_id = fo.kol_id AND v.created_at > fo.seen_at AND v.kind IN (1, 5) AND v.grade > 0 AND p.status = ?)
		 FROM follows fo JOIN kols k ON k.id = fo.kol_id
		 WHERE fo.user_id = ? ORDER BY fo.created_at DESC, fo.kol_id DESC`, StatusPublished, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []followRow
	for rows.Next() {
		var k followRow
		if err := rows.Scan(&k.ID, &k.Name, &k.AvatarKey, &k.HasNew); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

type kolPage struct {
	ID        uint64
	Name, Bio string
	AvatarKey *string
	Fans      uint64
	Followed  bool
}

// Kol is a KOL's public page. fans = fans_base + live follow count (data rule 1); followed is false for
// userID 0 (anonymous).
func (s *Store) Kol(ctx context.Context, kolID, userID uint64) (*kolPage, error) {
	var k kolPage
	err := s.DB.QueryRowContext(ctx,
		`SELECT id, name, bio, avatar_key, fans_base + (SELECT COUNT(*) FROM follows WHERE kol_id = k.id),
		        EXISTS(SELECT 1 FROM follows WHERE user_id = ? AND kol_id = k.id)
		 FROM kols k WHERE id = ?`, userID, kolID).Scan(&k.ID, &k.Name, &k.Bio, &k.AvatarKey, &k.Fans, &k.Followed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &k, err
}

// Follow is idempotent: following twice keeps the first follow. KOLs are never deleted, so checking
// existence first cannot race a delete.
func (s *Store) Follow(ctx context.Context, userID, kolID uint64, now time.Time) error {
	var one int
	err := s.DB.QueryRowContext(ctx, `SELECT 1 FROM kols WHERE id = ?`, kolID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx,
		`INSERT INTO follows (user_id, kol_id, created_at, seen_at) VALUES (?, ?, ?, ?) ON DUPLICATE KEY UPDATE user_id = user_id`,
		userID, kolID, now, now)
	return err
}

// MarkSeen notes that the user opened the KOL's page; somebody who does not follow the KOL leaves no trace.
func (s *Store) MarkSeen(ctx context.Context, userID, kolID uint64, now time.Time) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE follows SET seen_at = ? WHERE user_id = ? AND kol_id = ?`, now, userID, kolID)
	return err
}

func (s *Store) Unfollow(ctx context.Context, userID, kolID uint64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM follows WHERE user_id = ? AND kol_id = ?`, userID, kolID)
	return err
}
