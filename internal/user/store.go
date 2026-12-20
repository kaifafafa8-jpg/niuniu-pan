package user

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

const (
	statusActive = 1
	statusBanned = 2
)

var errNotFound = errors.New("user not found")

type User struct {
	ID              uint64
	Status          int
	MemberExpiresAt *time.Time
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

// Login replaces the session of the user owning recoveryHash, which logs out every other device.
// A banned user is returned untouched so the caller can report USER_BANNED.
func (s *Store) Login(ctx context.Context, recoveryHash, sessionHash []byte) (*User, error) {
	u, err := s.scan(s.DB.QueryRowContext(ctx,
		`SELECT id, status, member_expires_at FROM users WHERE recovery_hash = ?`, recoveryHash))
	if err != nil || u.Status == statusBanned {
		return u, err
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE users SET session_hash = ? WHERE id = ?`, sessionHash, u.ID)
	return u, err
}

func (s *Store) BySession(ctx context.Context, sessionHash []byte) (*User, error) {
	return s.scan(s.DB.QueryRowContext(ctx,
		`SELECT id, status, member_expires_at FROM users WHERE session_hash = ?`, sessionHash))
}

func (s *Store) scan(row *sql.Row) (*User, error) {
	var u User
	var exp sql.NullTime
	err := row.Scan(&u.ID, &u.Status, &exp)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	if exp.Valid {
		u.MemberExpiresAt = &exp.Time
	}
	return &u, nil
}
