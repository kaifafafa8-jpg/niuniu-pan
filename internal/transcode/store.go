package transcode

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"
)

// Video statuses (contract table videos).
const (
	videoUploading = 1
	videoQueued    = 2
	videoPlayable  = 3
	videoFailed    = 4
)

// store is the transcoder's SQL. Its database account may only SELECT and UPDATE videos, posts and kols
// (contract "转码机安全" 5), so nothing here inserts or deletes.
type store struct{ db *sql.DB }

// videoStatus is 0 when the video does not exist.
func (s *store) videoStatus(ctx context.Context, id uint64) (int, error) {
	var st int
	err := s.db.QueryRowContext(ctx, `SELECT status FROM videos WHERE id = ?`, id).Scan(&st)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return st, err
}

// transition is the conditional update every transcoder state write goes through (concurrency rule 1):
// false means the row was deleted or its status changed, and the caller must undo its side effects.
func (s *store) transition(ctx context.Context, id uint64, from, to int, set string, args ...any) (bool, error) {
	q := `UPDATE videos SET status = ?` + set + ` WHERE id = ? AND status = ?`
	res, err := s.db.ExecContext(ctx, q, append(append([]any{to}, args...), id, from)...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (s *store) queued(ctx context.Context) ([]uint64, error) {
	return s.ids(ctx, `SELECT id FROM videos WHERE status = ? ORDER BY id LIMIT 100`, videoQueued)
}

func (s *store) ids(ctx context.Context, q string, args ...any) ([]uint64, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []uint64
	for rows.Next() {
		var id uint64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// avatarKey reports whether the KOL exists and its current avatar key (nil when none).
func (s *store) avatarKey(ctx context.Context, kolID uint64) (bool, *string, error) {
	var key *string
	err := s.db.QueryRowContext(ctx, `SELECT avatar_key FROM kols WHERE id = ?`, kolID).Scan(&key)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil, nil
	}
	return err == nil, key, err
}

func (s *store) setAvatarKey(ctx context.Context, kolID uint64, key string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE kols SET avatar_key = ? WHERE id = ?`, key, kolID)
	return err
}

// expireUploads fails videos still waiting for their file after the token lifetime.
func (s *store) expireUploads(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE videos SET status = ? WHERE status = ? AND created_at < ?`,
		videoFailed, videoUploading, before)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// videoStatuses returns the status of each existing id; absent ids are missing from the map.
func (s *store) videoStatuses(ctx context.Context, ids []uint64) (map[uint64]int, error) {
	out := map[uint64]int{}
	for len(ids) > 0 {
		n := min(len(ids), 500)
		rows, err := s.db.QueryContext(ctx, `SELECT id, status FROM videos WHERE id IN (`+placeholders(n)+`)`, anys(ids[:n])...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id uint64
			var st int
			if err := rows.Scan(&id, &st); err != nil {
				rows.Close()
				return nil, err
			}
			out[id] = st
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		ids = ids[n:]
	}
	return out, nil
}

// avatarKeys returns the current avatar key of each existing KOL ("" when none).
func (s *store) avatarKeys(ctx context.Context, ids []uint64) (map[uint64]string, error) {
	out := map[uint64]string{}
	for len(ids) > 0 {
		n := min(len(ids), 500)
		rows, err := s.db.QueryContext(ctx, `SELECT id, COALESCE(avatar_key, '') FROM kols WHERE id IN (`+placeholders(n)+`)`, anys(ids[:n])...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id uint64
			var key string
			if err := rows.Scan(&id, &key); err != nil {
				rows.Close()
				return nil, err
			}
			out[id] = key
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		ids = ids[n:]
	}
	return out, nil
}

func placeholders(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }

func anys(ids []uint64) []any {
	out := make([]any, len(ids))
	for i, id := range ids {
		out[i] = id
	}
	return out
}

func parseID(s string) (uint64, bool) {
	id, err := strconv.ParseUint(s, 10, 64)
	return id, err == nil && id > 0
}
