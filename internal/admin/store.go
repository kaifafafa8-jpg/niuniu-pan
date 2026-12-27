// Package admin is the admin office: the accounts of the KOLs and the reviewers, the figures of all KOLs, the domains and
// the log (contract "M8").
package admin

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/discover"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/staff"
)

type Store struct{ DB *sql.DB }

// write does something and puts it into the log, both or neither.
func (s *Store) write(ctx context.Context, staffID uint64, now time.Time, do func(tx *sql.Tx) (what string, err error)) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	what, err := do(tx)
	if err == nil {
		err = staff.Log(ctx, tx, staffID, what, now)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

type accountRow struct {
	ID            uint64
	Account, Name string
	State         int
	LastLoginAt   *time.Time
}

type kolRow struct {
	accountRow
	AvatarKey      *string
	Bio            string
	FansBase       uint32
	Follows, Posts int
	PostsHidden    bool
}

const accountColumns = `a.id, a.account, a.name, IF(a.stopped, 3, IF(a.totp_secret IS NULL, 1, 2)), a.last_login_at`

func (a *accountRow) fields() []any {
	return []any{&a.ID, &a.Account, &a.Name, &a.State, &a.LastLoginAt}
}

// Kols lists KOLs by id descending, those whose name or account contains search.
func (s *Store) Kols(ctx context.Context, search string, before uint64, limit int) ([]kolRow, error) {
	return s.kols(ctx, `a.id < ? AND (a.name LIKE ? OR a.account LIKE ?) ORDER BY a.id DESC LIMIT ?`, before, httpx.Like(search), httpx.Like(search), limit)
}

func (s *Store) Kol(ctx context.Context, id uint64) (kolRow, error) {
	rows, err := s.kols(ctx, `a.id = ?`, id)
	if err == nil && len(rows) == 0 {
		err = staff.ErrNotFound
	}
	if err != nil {
		return kolRow{}, err
	}
	return rows[0], nil
}

func (s *Store) kols(ctx context.Context, where string, args ...any) ([]kolRow, error) {
	return query(ctx, s.DB, func(k *kolRow) []any {
		return append(k.fields(), &k.AvatarKey, &k.Bio, &k.FansBase, &k.Follows, &k.Posts, &k.PostsHidden)
	}, `SELECT `+accountColumns+`, a.avatar_key, a.bio, a.fans_base, (SELECT COUNT(*) FROM follows WHERE kol_id = a.id),
			(SELECT COUNT(*) FROM posts WHERE kol_id = a.id AND edit_of IS NULL), EXISTS (SELECT 1 FROM posts WHERE kol_id = a.id AND status = 8)
		FROM kols a WHERE `+where, args...)
}

// Reviewers leaves the admins out: only a command on the server touches those, or one admin could lock out all others.
func (s *Store) Reviewers(ctx context.Context, before uint64, limit int) ([]accountRow, error) {
	return query(ctx, s.DB, (*accountRow).fields, `SELECT `+accountColumns+` FROM staff a WHERE NOT a.admin AND a.id < ? ORDER BY a.id DESC LIMIT ?`, before, limit)
}

// InUse lists the KOLs who have logged in at least once.
func (s *Store) InUse(ctx context.Context) ([]accountRow, error) {
	return query(ctx, s.DB, (*accountRow).fields, `SELECT `+accountColumns+` FROM kols a WHERE a.last_login_at IS NOT NULL ORDER BY a.id`)
}

type logRow struct {
	ID        uint64
	At        time.Time
	Who, What string
}

func (s *Store) Log(ctx context.Context, search string, before uint64, limit int) ([]logRow, error) {
	like := httpx.Like(search)
	return query(ctx, s.DB, func(l *logRow) []any { return []any{&l.ID, &l.At, &l.Who, &l.What} },
		`SELECT * FROM (SELECT l.id, l.created_at, COALESCE(s.name, '服务器命令') who, l.what FROM logs l LEFT JOIN staff s ON s.id = l.staff_id) l
		 WHERE id < ? AND (who LIKE ? OR what LIKE ?) ORDER BY id DESC LIMIT ?`, before, like, like, limit)
}

func query[T any](ctx context.Context, db *sql.DB, fields func(*T) []any, q string, args ...any) ([]T, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []T
	for rows.Next() {
		var row T
		if err := rows.Scan(fields(&row)...); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func kolName(ctx context.Context, tx *sql.Tx, id uint64) (name string, err error) {
	err = tx.QueryRowContext(ctx, `SELECT name FROM kols WHERE id = ? FOR UPDATE`, id).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		err = staff.ErrNotFound
	}
	return name, err
}

func updateKol(ctx context.Context, tx *sql.Tx, id uint64, name, bio string, fansBase uint32) error {
	_, err := tx.ExecContext(ctx, `UPDATE kols SET name = ?, bio = ?, fans_base = ? WHERE id = ?`, name, bio, fansBase, id)
	return err
}

// showPosts takes a stopped KOL's published posts from the users (8) or gives them back (5); those the KOL has hidden (6)
// stay hidden. The ids are read without a lock and the rows then changed one by one through the primary key, for the
// reason in concurrency rule 4.
func showPosts(ctx context.Context, tx *sql.Tx, kolID uint64, show bool) error {
	from, to := discover.StatusPublished, discover.StatusStopped
	if show {
		from, to = to, from
	}
	rows, err := tx.QueryContext(ctx, `SELECT id FROM posts WHERE kol_id = ? AND status = ?`, kolID, from)
	if err != nil {
		return err
	}
	var ids []uint64
	for rows.Next() {
		var id uint64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE posts SET status = ? WHERE id = ? AND status = ?`, to, id, from); err != nil {
			return err
		}
	}
	return nil
}
