package user

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"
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

// Extend adds days to membership from max(now, current expiry) in one UPDATE, so concurrent renewals
// both count. The payment module will call this same function. now comes from the injected clock,
// the same one /me judges membership with.
func (s *Store) Extend(ctx context.Context, id uint64, days int, now time.Time) error {
	now = now.UTC().Truncate(time.Second)
	return s.updateOne(ctx, id,
		`UPDATE users SET member_expires_at = GREATEST(COALESCE(member_expires_at, ?), ?) + INTERVAL ? DAY WHERE id = ?`,
		now, now, days, id)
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
