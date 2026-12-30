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

// Tally counts posts of each kind: all of them, then those with each grade, 0 for a refusal.
type Tally map[post.Kind]*[5]int

// tally reads rows of kind, grade and how many; without a grade they only count among all.
func tally(ctx context.Context, q post.Queryer, query string, args ...any) (Tally, error) {
	type row struct {
		kind  post.Kind
		grade *int
		n     int
	}
	rows, err := post.Each(ctx, q, query, args, func(rows *sql.Rows, r *row) error { return rows.Scan(&r.kind, &r.grade, &r.n) })
	t := Tally{post.Resource: {}, post.Plain: {}, post.Paid: {}}
	for _, r := range rows {
		t[r.kind][0] += r.n
		if r.grade != nil {
			t[r.kind][1+*r.grade] += r.n
		}
	}
	return t, err
}

// Desk is the name of a reviewer, and what he has said at the desk today.
func (s *Store) Desk(ctx context.Context, staffID uint64, now time.Time) (name string, today Tally, err error) {
	if err = s.DB.QueryRowContext(ctx, `SELECT name FROM staff WHERE id = ?`, staffID).Scan(&name); err != nil {
		return name, nil, err
	}
	y, m, d := now.In(Beijing).Date()
	today, err = tally(ctx, s.DB, `SELECT kind, grade, COUNT(*) FROM verdicts WHERE staff_id = ? AND action = ? AND undone_at IS NULL AND created_at >= ? GROUP BY kind, grade`,
		staffID, post.ActionJudge, time.Date(y, m, d, 0, 0, 0, 0, Beijing).UTC())
	return name, today, err
}

// Day is what a KOL has posted on one day in Beijing.
type Day struct {
	Date string `json:"date"`
	N    Tally  `json:"n"`
}

// kolDays says of each post of a KOL on which day it counts: that of its publish time as it will be once it has passed. So a
// post that waits with something that would move that time (rule 18) counts when it was sent in, and only among all, for
// nobody has judged this yet. One that was never online counts when it was last sent in to be judged, a draft not at all.
const kolDays = `WITH w AS (SELECT p.*, p.sent_at IS NOT NULL AND
		(p.published_at IS NULL OR EXISTS (SELECT 1 FROM videos v WHERE v.post_id = p.id AND v.status IN (2, 5))) fresh
	FROM posts p WHERE p.kol_id = ?),
	d AS (SELECT id, kind, IF(fresh, NULL, IF(online, grade, 0)) grade, DATE(INTERVAL 8 HOUR + IF(fresh, sent_at, COALESCE(published_at,
		(SELECT v.sent_at FROM verdicts v WHERE v.post_id = w.id AND v.action = 1 ORDER BY v.id DESC LIMIT 1)))) day FROM w)`

// day is the one that a post counts on, with all that its KOL has posted on it; nil for a draft.
func (s *Store) day(ctx context.Context, tx *sql.Tx, p *post.Post) (*Day, error) {
	var at *time.Time
	if err := tx.QueryRowContext(ctx, kolDays+` SELECT day FROM d WHERE id = ?`, p.KolID, p.ID).Scan(&at); err != nil || at == nil {
		return nil, err
	}
	n, err := tally(ctx, tx, kolDays+` SELECT kind, grade, COUNT(*) FROM d WHERE day = ? GROUP BY kind, grade`, p.KolID, at)
	return &Day{at.Format(time.DateOnly), n}, err
}

// seen is a post with all that a reviewer is shown of it.
type seen struct {
	*post.Post
	videos []*post.Video
	// last is the last verdict from the desk that was not taken back, latest the last one of all; nil if there is none.
	last, latest *post.Verdict
	saves        int
	day          *Day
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
	if out.day, err = s.day(ctx, tx, out.Post); err != nil {
		return nil, err
	}
	saves, err := Saves(ctx, tx, []uint64{id})
	out.saves = saves[id]
	return &out, err
}

type historyRow struct {
	ID            uint64
	PostID        *uint64 // nil when the KOL has deleted the post, as Folder
	Kind          post.Kind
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
	q, args := `SELECT v.id, p.id, v.kind, v.created_at, s.name, k.name, v.text, p.folder_name, v.action,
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
		return rows.Scan(&r.ID, &r.PostID, &r.Kind, &r.At, &r.By, &r.Kol, &r.Text, &r.Folder, &r.Action, &r.Label, &r.Video, &r.Grade, &r.Reason, &r.UndoneAt, &r.UndoneBy)
	})
}

// Saves is how many users have each of these posts in 网盘: saved for free, or, of a paid post, bought.
func Saves(ctx context.Context, q post.Queryer, ids []uint64) (map[uint64]int, error) {
	out := map[uint64]int{}
	if len(ids) == 0 {
		return out, nil
	}
	in, args := list(ids)
	rows, err := post.Each(ctx, q, `SELECT post_id, COUNT(*) FROM user_saves WHERE post_id IN `+in+` GROUP BY post_id
		UNION ALL SELECT post_id, COUNT(*) FROM purchases WHERE post_id IN `+in+` GROUP BY post_id`, append(args, args...),
		func(rows *sql.Rows, r *[2]uint64) error { return rows.Scan(&r[0], &r[1]) })
	for _, r := range rows {
		out[r[0]] = int(r[1])
	}
	return out, err
}
