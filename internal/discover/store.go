// Package discover is M5 on the discover domain: the public feed, KOL pages and follows.
package discover

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
)

// FeedRow is a post that users see, with what its JSON needs of its KOL.
type FeedRow struct {
	ID, KolID           uint64
	KolName, FolderName string
	AvatarKey           *string
	Kind                post.Kind
	FolderMedia         post.Media
	Price               *int
	Count               int // of the videos that users can see
	Text                string
	MediaType           int
	Media               media.Files
	PublishedAt         time.Time
	RankAt              *time.Time // nil: not in the feed of everyone
	PinnedAt, Shelf     uint64     // Unix microseconds; PinnedAt is 0 when not pinned
	Grade               int
}

type Store struct{ DB *sql.DB }

// Cursor is the sort key of the last post of the previous page. PinnedAt counts only in one KOL's feed, Shelf in that of his
// paid posts, which has no At; At is rank_at in the feed of everyone, published_at in the others.
type Cursor struct {
	PinnedAt, Shelf uint64
	At              time.Time
	ID              uint64
}

// shown is rule 2: a post is in discover and on its KOL's page while it is online, its KOL has not hidden it, and no admin
// has hidden it along with the KOL's account.
const shown = `p.listed = TRUE AND p.kol_id NOT IN (SELECT id FROM kols WHERE hide_posts)`

// newest is the order of a feed, olderPost the condition for posts after an (At, id) cursor. The OR form (not a
// row comparison) lets MySQL range-scan idx_kol_feed.
const (
	newest    = `p.published_at DESC, p.id DESC`
	olderPost = `(p.published_at < ? OR (p.published_at = ? AND p.id < ?))`
)

// Feed lists the posts that users see. Everyone's go by rank_at, which is the publish time plus what the grade is worth, and
// without one a post is not in it (rule 26). One KOL's, all of them or one kind, go by the publish time, but begin with those
// he has pinned, the last pinned on top; pinned or not, they are in one order, which is idx_kol_feed read backwards. Only
// his paid ones by themselves are in an order of his own (rule 32).
func (s *Store) Feed(ctx context.Context, kolID uint64, kind post.Kind, after *Cursor, limit int) ([]FeedRow, error) {
	from, args := `posts p WHERE `+shown, []any{}
	if kolID != 0 {
		from += ` AND p.kol_id = ?`
		args = append(args, kolID)
	} else {
		from += ` AND p.rank_at IS NOT NULL`
	}
	if kind != 0 {
		from += ` AND p.kind = ?`
		args = append(args, kind)
	}
	first := after == nil
	if first {
		after = &Cursor{}
	}
	var order, older string
	var last []any
	switch {
	case kolID == 0:
		order, older, last = `p.rank_at DESC, p.id DESC`, `(p.rank_at < ? OR (p.rank_at = ? AND p.id < ?))`, []any{after.At, after.At, after.ID}
	case kind == post.Paid:
		order, older, last = `p.shelf DESC, p.id DESC`, `(p.shelf < ? OR (p.shelf = ? AND p.id < ?))`, []any{after.Shelf, after.Shelf, after.ID}
	default:
		order, older = `p.pinned_at DESC, `+newest, `(p.pinned_at < ? OR (p.pinned_at = ? AND `+olderPost+`))`
		last = []any{after.PinnedAt, after.PinnedAt, after.At, after.At, after.ID}
	}
	if !first {
		from += ` AND ` + older
		args = append(args, last...)
	}
	return s.page(ctx, from, order, args, limit)
}

// FollowingFeed lists the posts of the KOLs the user follows, newest first. STRAIGHT_JOIN: for a user who
// follows many, MySQL would rather read the posts of everyone, newest first, down to where the page starts.
func (s *Store) FollowingFeed(ctx context.Context, userID uint64, after *Cursor, limit int) ([]FeedRow, error) {
	from := `follows fo STRAIGHT_JOIN posts p ON p.kol_id = fo.kol_id WHERE fo.user_id = ? AND ` + shown
	args := []any{userID}
	if after != nil {
		from += ` AND ` + olderPost
		args = append(args, after.At, after.At, after.ID)
	}
	return s.page(ctx, from, newest, args, limit)
}

// page reads one page of a feed. Its ids are picked first, in an index alone. Joined in the same step, MySQL
// reads and sorts every post when there are few KOLs, or for a user who follows many.
func (s *Store) page(ctx context.Context, from, order string, args []any, limit int) ([]FeedRow, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT p.id, p.kol_id, k.name, k.avatar_key, p.kind, p.folder_media, p.price,
			(SELECT COUNT(*) FROM videos WHERE post_id = p.id AND status = 3),
			p.folder_name, v.text, v.media_type, v.media, p.published_at, p.rank_at, p.pinned_at, p.shelf, p.grade
		FROM posts p JOIN kols k ON k.id = p.kol_id JOIN versions v ON v.id = p.live_id
		JOIN (SELECT p.id FROM `+from+` ORDER BY `+order+` LIMIT ?) page ON page.id = p.id ORDER BY `+order, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FeedRow{}
	for rows.Next() {
		var p FeedRow
		err := rows.Scan(&p.ID, &p.KolID, &p.KolName, &p.AvatarKey, &p.Kind, &p.FolderMedia, &p.Price, &p.Count,
			&p.FolderName, &p.Text, &p.MediaType, &p.Media, &p.PublishedAt, &p.RankAt, &p.PinnedAt, &p.Shelf, &p.Grade)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Owned says which of these posts' folders a user has in 网盘, saved or bought.
func (s *Store) Owned(ctx context.Context, userID uint64, posts []FeedRow) (map[uint64]bool, error) {
	owned := map[uint64]bool{}
	if userID == 0 || len(posts) == 0 {
		return owned, nil
	}
	args := []any{userID}
	for _, p := range posts {
		args = append(args, p.ID)
	}
	of := ` WHERE user_id = ? AND post_id IN (?` + strings.Repeat(`, ?`, len(posts)-1) + `)`
	rows, err := post.Each(ctx, s.DB, `SELECT post_id FROM user_saves`+of+` UNION ALL SELECT post_id FROM purchases`+of, append(args, args...),
		func(rows *sql.Rows, id *uint64) error { return rows.Scan(id) })
	for _, id := range rows {
		owned[*id] = true
	}
	return owned, err
}

type followRow struct {
	ID        uint64
	Name      string
	AvatarKey *string
	HasNew    bool
}

// Follows lists every KOL the user follows, the last followed first. It is not paged: the page needs all of
// them to draw each follow button, and there are only as many as KOLs were created by hand. New is a video that the user can
// watch now and could not when he last opened the KOL's page (rule 4).
func (s *Store) Follows(ctx context.Context, userID uint64) ([]followRow, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT k.id, k.name, k.avatar_key, EXISTS (SELECT 1 FROM videos v JOIN posts p ON p.id = v.post_id
				WHERE v.kol_id = fo.kol_id AND v.ready_at > fo.seen_at AND v.status = 3 AND `+shown+`)
		 FROM follows fo JOIN kols k ON k.id = fo.kol_id
		 WHERE fo.user_id = ? ORDER BY fo.created_at DESC, fo.kol_id DESC`, userID)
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
	Kinds     []post.Kind // of the posts that users see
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
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	kinds, err := post.Each(ctx, s.DB, `SELECT DISTINCT p.kind FROM posts p WHERE p.kol_id = ? AND `+shown+` ORDER BY p.kind`, []any{kolID},
		func(rows *sql.Rows, kind *post.Kind) error { return rows.Scan(kind) })
	k.Kinds = []post.Kind{}
	for _, kind := range kinds {
		k.Kinds = append(k.Kinds, *kind)
	}
	return &k, err
}

// Follow is idempotent: following twice keeps the first follow. KOLs are never deleted, so checking
// existence first cannot race a delete.
func (s *Store) Follow(ctx context.Context, userID, kolID uint64, now time.Time) error {
	var one int
	err := s.DB.QueryRowContext(ctx, `SELECT 1 FROM kols WHERE id = ?`, kolID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return httpx.ErrNotFound
	}
	if err != nil {
		return err
	}
	// U3: all of the KOL's videos are old to him, also those that he cannot see now.
	seen, err := s.newest(ctx, `SELECT MAX(ready_at) FROM videos WHERE kol_id = ?`, kolID)
	if err == nil {
		_, err = s.DB.ExecContext(ctx,
			`INSERT INTO follows (user_id, kol_id, created_at, seen_at) VALUES (?, ?, ?, ?) ON DUPLICATE KEY UPDATE user_id = user_id`,
			userID, kolID, now, seen)
	}
	return err
}

// newest is the time that the query finds, 1970 when there is none.
func (s *Store) newest(ctx context.Context, query string, kolID uint64) (time.Time, error) {
	var t sql.NullTime
	err := s.DB.QueryRowContext(ctx, query, kolID).Scan(&t)
	if !t.Valid {
		t.Time = time.Unix(0, 0).UTC()
	}
	return t.Time, err
}

// MarkSeen is U2: the user opened the KOL's page. Somebody who does not follow the KOL leaves no trace.
func (s *Store) MarkSeen(ctx context.Context, userID, kolID uint64) error {
	seen, err := s.newest(ctx, `SELECT MAX(v.ready_at) FROM videos v JOIN posts p ON p.id = v.post_id WHERE v.kol_id = ? AND v.status = 3 AND `+shown, kolID)
	if err == nil {
		_, err = s.DB.ExecContext(ctx, `UPDATE follows SET seen_at = GREATEST(seen_at, ?) WHERE user_id = ? AND kol_id = ?`, seen, userID, kolID)
	}
	return err
}

func (s *Store) Unfollow(ctx context.Context, userID, kolID uint64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM follows WHERE user_id = ? AND kol_id = ?`, userID, kolID)
	return err
}
