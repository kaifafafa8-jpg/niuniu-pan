// Package review is the review back office (M7): the queue, what a reviewer sees of a post, the record of all verdicts, and
// the figures. What a verdict does is in internal/post.
package review

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
)

type Store struct{ DB *sql.DB }

// Queue is every post that can be judged now, the longest waiting first.
func (s *Store) Queue(ctx context.Context) ([]*post.Post, error) {
	posts, err := post.Load(ctx, s.DB, `p.sent_at IS NOT NULL ORDER BY p.sent_at, p.id`)
	return slices.DeleteFunc(posts, func(p *post.Post) bool { return !p.CanJudge() }), err
}

// Desk is the name of a reviewer, and how often everybody together has given each grade at the desk today, 0 for a refusal.
func (s *Store) Desk(ctx context.Context, staffID uint64, now time.Time) (name string, today [4]int, err error) {
	if err = s.DB.QueryRowContext(ctx, `SELECT name FROM staff WHERE id = ?`, staffID).Scan(&name); err != nil {
		return name, today, err
	}
	y, m, d := now.In(Beijing).Date()
	rows, err := post.Each(ctx, s.DB, `SELECT grade, COUNT(*) FROM verdicts WHERE action = ? AND undone_at IS NULL AND created_at >= ? GROUP BY grade`,
		[]any{post.ActionJudge, time.Date(y, m, d, 0, 0, 0, 0, Beijing).UTC()},
		func(rows *sql.Rows, r *[2]int) error { return rows.Scan(&r[0], &r[1]) })
	for _, r := range rows {
		today[r[0]] = r[1]
	}
	return name, today, err
}

// seen is a post with all that a reviewer is shown of it.
type seen struct {
	*post.Post
	videos []*post.Video
	// last is the last verdict from the desk that was not taken back, latest the last one of all; nil if there is none.
	last, latest *post.Verdict
	saves        int
}

// See reads it in one snapshot, or a verdict in the middle would leave half of the old and half of the new.
func (s *Store) See(ctx context.Context, id uint64) (*seen, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var out seen
	if out.Post, err = post.One(ctx, tx, id, 0); err != nil {
		return nil, err
	}
	if out.videos, err = post.Reviewed(ctx, tx, id); err != nil {
		return nil, err
	}
	if out.last, err = post.Last(ctx, tx, id, true); err != nil {
		return nil, err
	}
	if out.latest, err = post.Last(ctx, tx, id, false); err != nil {
		return nil, err
	}
	return &out, tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM user_saves WHERE post_id = ?`, id).Scan(&out.saves)
}

type historyRow struct {
	ID            uint64
	PostID        *uint64 // nil when the KOL has deleted the post, as Folder
	At            time.Time
	By, Kol, Text string
	Folder        *string
	Action        int
	Label, Video  *string
	Grade         *int
	Reason        *string
	UndoneAt      *time.Time
	UndoneBy      *string
}

// History lists verdicts, the last first, with the names of today; before is the id of the last one of the page before.
// The label is that of the submission when it was judged.
func (s *Store) History(ctx context.Context, search string, grade *int, before uint64, limit int) ([]*historyRow, error) {
	q, args := `SELECT v.id, p.id, v.created_at, s.name, k.name, v.text, p.folder_name, v.action,
			CASE WHEN v.action <> 1 THEN NULL
				WHEN EXISTS (SELECT 1 FROM verdicts e WHERE e.post_id = v.post_id AND e.id < v.id AND e.action = 1 AND e.grade > 0) THEN 'change'
				WHEN EXISTS (SELECT 1 FROM verdicts e WHERE e.post_id = v.post_id AND e.id < v.id AND e.action = 1 AND e.undone_at IS NULL) THEN 'again'
				ELSE 'new' END,
			IF(v.action = 5, v.videos->>'$[0][1]', NULL), v.grade, v.reason, v.undone_at, u.name
		FROM verdicts v JOIN staff s ON s.id = v.staff_id JOIN kols k ON k.id = v.kol_id LEFT JOIN posts p ON p.id = v.post_id LEFT JOIN staff u ON u.id = v.undone_by
		WHERE v.id < ?`, []any{before}
	if grade != nil {
		q, args = q+` AND v.grade = ?`, append(args, *grade)
	}
	if search != "" {
		like := httpx.Like(search)
		q, args = q+` AND (k.name LIKE ? OR v.text LIKE ? OR p.folder_name LIKE ? OR s.name LIKE ?)`, append(args, like, like, like, like)
	}
	return post.Each(ctx, s.DB, q+` ORDER BY v.id DESC LIMIT ?`, append(args, limit), func(rows *sql.Rows, r *historyRow) error {
		return rows.Scan(&r.ID, &r.PostID, &r.At, &r.By, &r.Kol, &r.Text, &r.Folder, &r.Action, &r.Label, &r.Video, &r.Grade, &r.Reason, &r.UndoneAt, &r.UndoneBy)
	})
}

// Saves is how many users have saved each of these posts.
func (s *Store) Saves(ctx context.Context, ids []uint64) (map[uint64]int, error) {
	out := map[uint64]int{}
	if len(ids) == 0 {
		return out, nil
	}
	in, args := list(ids)
	rows, err := post.Each(ctx, s.DB, `SELECT post_id, COUNT(*) FROM user_saves WHERE post_id IN `+in+` GROUP BY post_id`, args,
		func(rows *sql.Rows, r *[2]uint64) error { return rows.Scan(&r[0], &r[1]) })
	for _, r := range rows {
		out[r[0]] = int(r[1])
	}
	return out, err
}
