// Package kol is the KOL back office (M4): his profile and his posts. What he may do with a post is in internal/post.
package kol

import (
	"context"
	"database/sql"
	"errors"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
)

type Store struct{ DB *sql.DB }

type profile struct {
	ID             uint64
	Account, Name  string
	Bio            string
	AvatarKey      *string
	FansBase, Fans uint64
}

// Profile counts follows live: there is no counter column to drift (data rule 1).
func (s *Store) Profile(ctx context.Context, id uint64) (*profile, error) {
	var p profile
	err := s.DB.QueryRowContext(ctx,
		`SELECT id, account, name, bio, avatar_key, fans_base, fans_base + (SELECT COUNT(*) FROM follows WHERE kol_id = k.id)
		 FROM kols k WHERE id = ?`, id).Scan(&p.ID, &p.Account, &p.Name, &p.Bio, &p.AvatarKey, &p.FansBase, &p.Fans)
	if errors.Is(err, sql.ErrNoRows) {
		err = httpx.ErrNotFound
	}
	return &p, err
}

// UpdateProfile sets the fields that are not nil.
func (s *Store) UpdateProfile(ctx context.Context, id uint64, name, bio *string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE kols SET name = COALESCE(?, name), bio = COALESCE(?, bio) WHERE id = ?`, name, bio, id)
	return err
}
