package user

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
)

const (
	statusActive = 1
	statusBanned = 2
)

// ErrNotFound means no user matched.
var ErrNotFound = errors.New("user not found")

type User struct {
	ID              uint64
	Status          int
	MemberExpiresAt *time.Time
	SessionHash     []byte // nil when no device is logged in
}

// Banned reports whether the account is blocked everywhere (decision B).
func (u *User) Banned() bool { return u.Status == statusBanned }

// IsMember judges membership by the server clock only.
func (u *User) IsMember(now time.Time) bool { return memberDaysLeft(u.MemberExpiresAt, now) > 0 }

// Sid is the first 8 bytes of the current session hash, in hex. Play signatures carry it, so a device
// that was logged out cannot start new playback (N4). It is "" when no device is logged in.
func (u *User) Sid() string {
	if len(u.SessionHash) < 8 {
		return ""
	}
	return hex.EncodeToString(u.SessionHash[:8])
}

type Store struct{ DB *sql.DB }

func (s *Store) Create(ctx context.Context, recoveryHash, sessionHash []byte, now time.Time) (uint64, error) {
	res, err := s.DB.ExecContext(ctx,
		`INSERT INTO users (recovery_hash, session_hash, created_at) VALUES (?, ?, ?)`,
		recoveryHash, sessionHash, now)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	return uint64(id), err
}

// Login replaces the session of the active user owning recoveryHash, which logs out every other device.
// The condition sits in the UPDATE itself so a concurrent ban or recovery reset cannot be overtaken.
// A banned user is returned with its status so the caller can report USER_BANNED.
func (s *Store) Login(ctx context.Context, recoveryHash, sessionHash []byte) (*User, error) {
	res, err := s.DB.ExecContext(ctx,
		`UPDATE users SET session_hash = ? WHERE recovery_hash = ? AND status = ?`,
		sessionHash, recoveryHash, statusActive)
	if err != nil {
		return nil, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	u, err := s.scan(s.DB.QueryRowContext(ctx,
		`SELECT id, status, member_expires_at, session_hash FROM users WHERE recovery_hash = ?`, recoveryHash))
	if err == nil && n == 0 && u.Status != statusBanned {
		return nil, ErrNotFound // unbanned between the two statements; the session was not issued
	}
	return u, err
}

func (s *Store) BySession(ctx context.Context, sessionHash []byte) (*User, error) {
	return s.scan(s.DB.QueryRowContext(ctx,
		`SELECT id, status, member_expires_at, session_hash FROM users WHERE session_hash = ?`, sessionHash))
}

// ByID is the primary-key lookup the HLS endpoints use to re-check ban and session on every request.
func (s *Store) ByID(ctx context.Context, id uint64) (*User, error) {
	return s.scan(s.DB.QueryRowContext(ctx,
		`SELECT id, status, member_expires_at, session_hash FROM users WHERE id = ?`, id))
}

func (s *Store) scan(row *sql.Row) (*User, error) {
	var u User
	var exp sql.NullTime
	err := row.Scan(&u.ID, &u.Status, &exp, &u.SessionHash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if exp.Valid {
		u.MemberExpiresAt = &exp.Time
	}
	return &u, nil
}

// extendSQL is the one statement that adds membership days, for an admin and for a paid order alike: from
// max(now, current expiry), in one UPDATE, so concurrent renewals both count. now comes from the injected
// clock, the same one /me judges membership with.
const extendSQL = `UPDATE users SET member_expires_at = GREATEST(COALESCE(member_expires_at, ?), ?) + INTERVAL ? DAY WHERE id = ?`

func (s *Store) Extend(ctx context.Context, id uint64, days int, now time.Time) error {
	now = now.UTC().Truncate(time.Second)
	return s.updateOne(ctx, id, extendSQL, now, now, days, id)
}

const (
	orderPending  = 1
	orderPaid     = 2
	orderMismatch = 3
	orderRefund   = 4
)

// Settle records that paidFen came in for an order. The full price gives what was ordered to whoever ordered it, banned or
// not and however late: the order's days, or the folder of its post. Any other amount gives nothing, and nor does a folder
// that he must not get (see give): both are left to an operator. A payment is reported many times and in parallel: the row
// lock lets one report at a time through, and only the first finds the order pending. An error means "not recorded, as far
// as known": call again, it cannot give twice. No other code may give what an order is for (contract, concurrency rule 5).
func (s *Store) Settle(ctx context.Context, orderID uint64, paidFen int, now time.Time) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var userID, postID uint64
	var fen, status int
	var days *int // nil: a folder was ordered
	if err := tx.QueryRowContext(ctx, `SELECT user_id, fen, days, COALESCE(post_id, 0), status FROM orders WHERE id = ? FOR UPDATE`,
		orderID).Scan(&userID, &fen, &days, &postID, &status); err != nil {
		return err
	}
	if status != orderPending {
		return nil
	}
	// The alerts come before the commit: after one whose answer is lost, nothing would come back here to say it.
	now, status = now.UTC().Truncate(time.Second), orderPaid
	switch {
	case paidFen != fen:
		status = orderMismatch
		slog.Error("ALERT order paid with a wrong amount, nothing given", "user_id", userID, "order_id", orderID, "fen", fen, "paid_fen", paidFen)
	case days != nil:
		res, err := tx.ExecContext(ctx, extendSQL, now, now, *days, userID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n != 1 {
			return fmt.Errorf("order %d: its user %d is gone", orderID, userID)
		}
	default:
		err := give(ctx, tx, userID, postID, now)
		if errors.Is(err, ErrNotForSale) || errors.Is(err, ErrHas) {
			status = orderRefund
			slog.Error("ALERT order to be refunded, nothing given", "user_id", userID, "order_id", orderID, "post_id", postID, "paid_fen", paidFen, "why", err.Error())
		} else if err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE orders SET status = ? WHERE id = ?`, status, orderID); err != nil {
		return err
	}
	return tx.Commit()
}

var (
	ErrNotForSale = errors.New("no paid post that is online")
	ErrHas        = errors.New("the user has it already")
)

// give puts the folder of a paid post into the user's 网盘 (U5), for good. The post stays locked, so that nobody takes it
// down in between; that its KOL has hidden it does not matter. Whether the user has it already is not asked first: two
// orders that come in at the same time would both be told that he does not.
func give(ctx context.Context, tx *sql.Tx, userID, postID uint64, now time.Time) error {
	var one int
	err := tx.QueryRowContext(ctx, `SELECT 1 FROM posts WHERE id = ? AND kind = ? AND online = TRUE FOR SHARE`, postID, post.Paid).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotForSale
	}
	if err != nil {
		return err
	}
	seen, err := post.Newest(ctx, tx, postID)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO purchases (user_id, post_id, bought_at, seen_at) VALUES (?, ?, ?, ?)`, userID, postID, now, seen)
	var me *mysql.MySQLError
	if errors.As(err, &me) && me.Number == 1062 {
		return ErrHas
	}
	return err
}

// Give is for an operator: what somebody has paid the wrong amount for, or a trial before payment is connected. It leaves
// all orders as they are.
func (s *Store) Give(ctx context.Context, id, postID uint64, now time.Time) error {
	if _, err := s.ByID(ctx, id); err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := give(ctx, tx, id, postID, now.UTC().Truncate(time.Second)); err != nil {
		return err
	}
	return tx.Commit()
}

// SetExpiry overwrites the expiry; it exists to correct mistakes.
func (s *Store) SetExpiry(ctx context.Context, id uint64, at time.Time) error {
	return s.updateOne(ctx, id, `UPDATE users SET member_expires_at = ? WHERE id = ?`, at.UTC().Truncate(time.Second), id)
}

// SetBanned takes effect on the next request: every auth path reads status from the database.
func (s *Store) SetBanned(ctx context.Context, id uint64, banned bool) error {
	status := statusActive
	if banned {
		status = statusBanned
	}
	return s.updateOne(ctx, id, `UPDATE users SET status = ? WHERE id = ?`, status, id)
}

// ResetRecovery replaces the recovery code and clears the session, logging out every device (N6).
// The new code is returned once and never stored.
func (s *Store) ResetRecovery(ctx context.Context, id uint64) (string, error) {
	code := newRecoveryCode()
	err := s.updateOne(ctx, id, `UPDATE users SET recovery_hash = ?, session_hash = NULL WHERE id = ?`,
		hash(normalizeRecoveryCode(code)), id)
	return code, err
}

// updateOne runs an UPDATE on one user and reports ErrNotFound when the id does not exist.
// MySQL counts only changed rows, so 0 affected may also mean "already that value"; a lookup tells them apart.
func (s *Store) updateOne(ctx context.Context, id uint64, query string, args ...any) error {
	res, err := s.DB.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return err
	}
	var one int
	err = s.DB.QueryRowContext(ctx, `SELECT 1 FROM users WHERE id = ?`, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}
