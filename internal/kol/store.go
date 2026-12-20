// Package kol is M4, the KOL back office. For now it holds only what the admin commands need.
package kol

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/bcrypt"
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
