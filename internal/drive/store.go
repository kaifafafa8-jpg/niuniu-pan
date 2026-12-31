package drive

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
)

// Store reads what users see. Rule 1: they can watch a video that has passed (status 3) while its post is online.
type Store struct{ DB *sql.DB }

// table is where a user has folders: what he saved, all of them of resource posts, or what he bought, all of paid posts
// (rule 27). Both have user_id, post_id, pinned and seen_at.
type table struct {
	name, at string // the column that the list goes by
	where    string // what the list leaves out
	more     string // what only the list of bought folders tells: bio, fans, and whether the user has pinned the KOL
	fans     string // joins the followers of these KOLs, counted once for each and not once for each folder; asks for the user
}

var (
	saved = table{"user_saves", "saved_at", ` AND p.online = TRUE`, `'', 0, FALSE`, ``}
	// One that is taken down stays in the list, but nothing of what is in it (rule 3).
	bought = table{"purchases", "bought_at", ``, `k.bio, k.fans_base + c.n, EXISTS (SELECT 1 FROM kol_pins WHERE user_id = s.user_id AND kol_id = k.id)`,
		` JOIN (SELECT kol_id, (SELECT COUNT(*) FROM follows WHERE kol_id = o.kol_id) n
			FROM (SELECT DISTINCT p.kol_id FROM purchases s STRAIGHT_JOIN posts p ON p.id = s.post_id WHERE s.user_id = ?) o) c ON c.kol_id = p.kol_id`}
)

// open is the condition for a user to look into a folder: discover shows its post, or he has it already. Not online, it is
// gone for everybody.
const open = `p.kind <> 2 AND p.online = TRUE AND (p.listed AND NOT k.hide_posts OR ` + has + `)`

// has: the folder is in the user's 网盘.
const has = `(EXISTS (SELECT 1 FROM user_saves WHERE user_id = ? AND post_id = p.id) OR EXISTS (SELECT 1 FROM purchases WHERE user_id = ? AND post_id = p.id))`

// find is ErrNotFound unless the user has the folder there.
func (s *Store) find(ctx context.Context, t table, userID, folderID uint64) (online bool, err error) {
	err = s.DB.QueryRowContext(ctx, `SELECT p.online FROM `+t.name+` s JOIN posts p ON p.id = s.post_id WHERE s.user_id = ? AND s.post_id = ?`,
		userID, folderID).Scan(&online)
	return online, notFound(err)
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return httpx.ErrNotFound
	}
	return err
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
		err = tx.QueryRowContext(ctx, `SELECT 1 FROM posts p JOIN kols k ON k.id = p.kol_id WHERE p.id = ? AND p.kind = ? AND `+open,
			folderID, post.Resource, userID, userID).Scan(&one)
	}
	if err != nil {
		return notFound(err)
	}
	seen, err := post.Newest(ctx, tx, folderID)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO user_saves (user_id, post_id, saved_at, seen_at) VALUES (?, ?, ?, ?) ON DUPLICATE KEY UPDATE saved_at = ?`,
		userID, folderID, now, seen, now); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Unsave(ctx context.Context, userID, folderID uint64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM user_saves WHERE user_id = ? AND post_id = ?`, userID, folderID)
	return err
}

func (s *Store) SetPinned(ctx context.Context, t table, userID, folderID uint64, pinned bool) error {
	// Asked first: an UPDATE that changes nothing affects no row, whether there is none or it is pinned already.
	_, err := s.find(ctx, t, userID, folderID)
	if err == nil {
		_, err = s.DB.ExecContext(ctx, `UPDATE `+t.name+` SET pinned = ? WHERE user_id = ? AND post_id = ?`, pinned, userID, folderID)
	}
	return err
}

// SetKolPinned pins a KOL of whom the user has bought something.
func (s *Store) SetKolPinned(ctx context.Context, userID, kolID uint64, pinned bool) error {
	var one int
	err := s.DB.QueryRowContext(ctx, `SELECT 1 FROM purchases s JOIN posts p ON p.id = s.post_id WHERE s.user_id = ? AND p.kol_id = ? LIMIT 1`, userID, kolID).Scan(&one)
	if err != nil {
		return notFound(err)
	}
	q := `DELETE FROM kol_pins WHERE user_id = ? AND kol_id = ?`
	if pinned {
		q = `INSERT INTO kol_pins (user_id, kol_id) VALUES (?, ?) ON DUPLICATE KEY UPDATE user_id = user_id`
	}
	_, err = s.DB.ExecContext(ctx, q, userID, kolID)
	return err
}

type kolRow struct {
	ID        uint64
	Name      string
	AvatarKey *string
	Bio       string
	Fans      uint64
	Pinned    bool
}

type folderRow struct {
	ID         uint64
	Name       string
	Media      post.Media
	Online     bool
	FrontKey   *string
	Kol        kolRow
	At         time.Time // saved or bought
	Pinned     bool
	SeenAt     time.Time
	Count      uint64
	HasUpdate  bool
	First      uint64 // the video that lends its cover, 0 when there is none
	FirstCover *string
}

// Folders lists newest first by (t.at, post_id); pinned folders keep their place, the page sorts them. The name is joined
// live, so a rename shows at once. The videos are read live too, once per folder and in the same statement, through the
// folder's index: no counter column (data rule 1), no query per folder. Of a post that is not online there are none, and a
// saved one is left out with its row untouched, so it comes back to its place. The cover is found by (post_id, position, id),
// although there is one post_id: without it in the order MySQL sorts the whole folder. after is nil on the first page.
func (s *Store) Folders(ctx context.Context, t table, userID uint64, after *folderRow, limit int) ([]*folderRow, error) {
	q := `SELECT p.id, p.folder_name, p.folder_media, p.online, IF(p.online, p.front_key, NULL), k.id, k.name, k.avatar_key, ` + t.more + `,
			s.` + t.at + `, s.pinned, s.seen_at, v.playable, COALESCE(v.newest > s.seen_at, FALSE), COALESCE(f.id, 0), f.cover_key
		FROM ` + t.name + ` s JOIN posts p ON p.id = s.post_id JOIN kols k ON k.id = p.kol_id` + t.fans + `
		JOIN LATERAL (SELECT COUNT(*) playable, MAX(ready_at) newest FROM videos WHERE post_id = p.id AND status = 3 AND p.online) v
		LEFT JOIN LATERAL (SELECT id, cover_key FROM videos WHERE post_id = p.id AND status = 3 AND p.online ORDER BY post_id, position, id LIMIT 1) f ON TRUE
		WHERE s.user_id = ?` + t.where
	args := []any{userID}
	if t == bought {
		args = append(args, userID)
	}
	if after != nil {
		q += ` AND (s.` + t.at + ` < ? OR (s.` + t.at + ` = ? AND s.post_id < ?))`
		args = append(args, after.At, after.At, after.ID)
	}
	q += ` ORDER BY s.` + t.at + ` DESC, s.post_id DESC LIMIT ?`
	return post.Each(ctx, s.DB, q, append(args, limit), func(rows *sql.Rows, r *folderRow) error {
		return rows.Scan(&r.ID, &r.Name, &r.Media, &r.Online, &r.FrontKey, &r.Kol.ID, &r.Kol.Name, &r.Kol.AvatarKey, &r.Kol.Bio, &r.Kol.Fans, &r.Kol.Pinned,
			&r.At, &r.Pinned, &r.SeenAt, &r.Count, &r.HasUpdate, &r.First, &r.FirstCover)
	})
}

type videoRow struct {
	ID          uint64
	Position    uint32
	Title       string
	DurationSec *uint32
	CoverKey    *string
	Picture     *media.File // when it is one, and no video
	ReadyAt     time.Time
}

// Open lists the videos of a folder that the user has, in the KOL's order, (position, id) ascending; after is the
// last of the previous page. The first page (after is nil) is how the server learns that the user opened the folder (U2):
// what is noted is the newest video there was before the page was read, so one that comes in between is an update next time.
// A bought folder that is taken down is ErrNotFound: its user must be told, for he has paid.
func (s *Store) Open(ctx context.Context, t table, userID, folderID uint64, after *videoRow, limit int) ([]*videoRow, error) {
	online, err := s.find(ctx, t, userID, folderID)
	if err == nil && !online && t == bought {
		err = httpx.ErrNotFound
	}
	var seen time.Time
	if err == nil && after == nil {
		seen, err = post.Newest(ctx, s.DB, folderID)
	}
	if err != nil {
		return nil, err
	}
	first := after == nil
	if first {
		after = &videoRow{}
	}
	rows, err := post.Each(ctx, s.DB, `SELECT v.id, v.position, v.title, v.duration_sec, v.cover_key, v.picture, v.ready_at FROM videos v JOIN posts p ON p.id = v.post_id
		WHERE v.post_id = ? AND v.status = 3 AND p.online = TRUE AND (v.position > ? OR v.position = ? AND v.id > ?) ORDER BY v.position, v.id LIMIT ?`,
		[]any{folderID, after.Position, after.Position, after.ID, limit}, func(rows *sql.Rows, v *videoRow) error {
			return rows.Scan(&v.ID, &v.Position, &v.Title, &v.DurationSec, &v.CoverKey, post.JSON{To: &v.Picture}, &v.ReadyAt)
		})
	if err == nil && first && len(rows) > 0 { // none: it may have been taken down after find
		_, err = s.DB.ExecContext(ctx, `UPDATE `+t.name+` SET seen_at = GREATEST(seen_at, ?) WHERE user_id = ? AND post_id = ?`, seen, userID, folderID)
	}
	return rows, err
}

type previewRow struct {
	Kol    kolRow
	Name   string
	Kind   post.Kind
	Price  *int
	Bought bool
	Count  uint64
	Videos []videoRow
}

// Preview is what a user sees of a folder before he saves or buys it: how many videos there are, and the first limit of
// them. One statement, so that the number and the videos are of the same moment. What costs money is not shown before.
func (s *Store) Preview(ctx context.Context, userID, folderID uint64, limit int) (*previewRow, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT k.id, k.name, k.avatar_key, p.folder_name, p.kind, p.price,
			EXISTS (SELECT 1 FROM purchases WHERE user_id = ? AND post_id = p.id), COUNT(v.id) OVER (), v.id, v.title, v.duration_sec, v.cover_key, v.ready_at
		FROM posts p JOIN kols k ON k.id = p.kol_id LEFT JOIN videos v ON v.post_id = p.id AND v.status = 3
		WHERE p.id = ? AND `+open+` ORDER BY v.position, v.id LIMIT ?`, userID, folderID, userID, userID, limit)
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
		if err := rows.Scan(&p.Kol.ID, &p.Kol.Name, &p.Kol.AvatarKey, &p.Name, &p.Kind, &p.Price, &p.Bought, &p.Count,
			&id, &title, &v.DurationSec, &v.CoverKey, &readyAt); err != nil {
			return nil, err
		}
		if id != nil && p.Kind == post.Resource {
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

// CanPlay is ErrNotFound unless the user has the folder of this video and can see it. A free one takes a membership.
func (s *Store) CanPlay(ctx context.Context, userID, videoID uint64) (free bool, err error) {
	var kind post.Kind
	err = s.DB.QueryRowContext(ctx, `SELECT p.kind FROM videos v JOIN posts p ON p.id = v.post_id
		WHERE v.id = ? AND v.status = 3 AND p.online = TRUE AND p.folder_media = ? AND `+has, videoID, post.OfVideos, userID, userID).Scan(&kind)
	return kind == post.Resource, notFound(err)
}

var errBrokenVideo = errors.New("transcoded video lacks playlist or enc_key")

// Film is what playing a video takes: the stored list of its segments and its sealed key. ErrNotFound unless users can see
// it.
func (s *Store) Film(ctx context.Context, videoID uint64) (playlist string, key []byte, err error) {
	return s.film(ctx, `v.id = ? AND v.status = 3 AND p.online = TRUE`, videoID)
}

// OfficeFilm is Film for a KOL's own videos, and with kolID 0 for the reviewers: whatever is transcoded. A picture is
// nothing to play for anybody.
func (s *Store) OfficeFilm(ctx context.Context, kolID, videoID uint64) (playlist string, key []byte, err error) {
	return s.film(ctx, `v.id = ? AND v.status IN (3, 5, 6) AND ? IN (0, v.kol_id)`, videoID, kolID)
}

func (s *Store) film(ctx context.Context, where string, args ...any) (playlist string, key []byte, err error) {
	var p sql.NullString
	err = s.DB.QueryRowContext(ctx, `SELECT v.playlist, v.enc_key FROM videos v JOIN posts p ON p.id = v.post_id WHERE v.picture IS NULL AND `+where, args...).Scan(&p, &key)
	if err == nil && (!p.Valid || key == nil) {
		err = errBrokenVideo
	}
	return p.String, key, notFound(err)
}
