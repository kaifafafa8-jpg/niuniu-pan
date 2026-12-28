package transcode

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Statuses this process gives, or looks for (contract tables videos and posts). It knows nothing of reviews: that a file is
// done is all it says, and the API works out the rest.
const (
	videoUploading = 1
	videoQueued    = 2
	videoFailed    = 4
	videoFresh     = 5

	postUploading  = 1
	postProcessing = 2
	postFailed     = 3
	postComplete   = 4
	postRefused    = 7
)

// rowUploading and rowQueued are the statuses both tables share, for code that handles either (a job).
const (
	rowUploading = 1
	rowQueued    = 2
)

// store is the transcoder's SQL. Its database account may only SELECT and UPDATE videos and posts, and two columns of kols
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
// table is "videos" or "posts", never input.
func (s *store) transition(ctx context.Context, table string, id uint64, from, to int, set string, args ...any) (bool, error) {
	q := `UPDATE ` + table + ` SET status = ?` + set + ` WHERE id = ? AND status = ?`
	res, err := s.db.ExecContext(ctx, q, append(append([]any{to}, args...), id, from)...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// queued lists the queue: folder videos and video posts in status 2 (only video posts ever are).
func (s *store) queued(ctx context.Context) ([]job, error) {
	videos, err := s.ids(ctx, `SELECT id FROM videos WHERE status = ? ORDER BY id LIMIT 100`, videoQueued)
	if err != nil {
		return nil, err
	}
	posts, err := s.ids(ctx, `SELECT id FROM posts WHERE status = ? ORDER BY id LIMIT 100`, postProcessing)
	if err != nil {
		return nil, err
	}
	var out []job
	for _, id := range posts {
		out = append(out, job{post: true, id: id}) // first: a post's video is at most 50MB
	}
	for _, id := range videos {
		out = append(out, job{id: id})
	}
	return out, nil
}

// postInfo is what an upload to a post needs; status 0 means the post does not exist.
type postInfo struct {
	kolID                         uint64
	status, mediaType, mediaCount int
}

func (s *store) post(ctx context.Context, id uint64) (postInfo, error) {
	var p postInfo
	err := s.db.QueryRowContext(ctx, `SELECT kol_id, status, media_type, media_count FROM posts WHERE id = ?`, id).
		Scan(&p.kolID, &p.status, &p.mediaType, &p.mediaCount)
	if errors.Is(err, sql.ErrNoRows) {
		return postInfo{}, nil
	}
	return p, err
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

// switchCover sets a video's cover key and returns the one it replaced; found is false when the video is
// gone. The read and the write share a row lock, so the old key returned is the one actually replaced.
func (s *store) switchCover(ctx context.Context, videoID uint64, key string) (old *string, found bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `SELECT cover_key FROM videos WHERE id = ? FOR UPDATE`, videoID).Scan(&old)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE videos SET cover_key = ? WHERE id = ?`, key, videoID); err != nil {
		return nil, false, err
	}
	return old, true, tx.Commit()
}

// expireUploads fails videos and posts still waiting for their files after the token lifetime. It reads
// their ids without locking, then fails them one by one through transition, by primary key. A single
// UPDATE ... WHERE status = ? locks the status index entries first and the rows second (or, in a small
// table, every row of a full primary-key scan), the reverse of the transcoder's updates and of deleting
// a folder or a post (row first, then its index entries): the two deadlocked and MySQL rolled one of them
// back. One row per statement holds nothing while it waits.
func (s *store) expireUploads(ctx context.Context, before time.Time) (int64, error) {
	var total int64
	for _, q := range []struct {
		table             string
		uploading, failed int
	}{{"videos", videoUploading, videoFailed}, {"posts", postUploading, postFailed}} {
		ids, err := s.ids(ctx, `SELECT id FROM `+q.table+` WHERE status = ? AND created_at < ?`, q.uploading, before)
		if err != nil {
			return total, err
		}
		for _, id := range ids {
			ok, err := s.transition(ctx, q.table, id, q.uploading, q.failed, "")
			if err != nil {
				return total, err
			}
			if ok {
				total++
			}
		}
	}
	return total, nil
}

// statuses returns the status of each existing id of table ("videos" or "posts"); absent ids are missing
// from the map.
func (s *store) statuses(ctx context.Context, table string, ids []uint64) (map[uint64]int, error) {
	out := map[uint64]int{}
	for len(ids) > 0 {
		n := min(len(ids), 500)
		rows, err := s.db.QueryContext(ctx, `SELECT id, status FROM `+table+` WHERE id IN (`+placeholders(n)+`)`, anys(ids[:n])...)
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
	return s.keys(ctx, `SELECT id, COALESCE(avatar_key, '') FROM kols WHERE id IN `, ids)
}

// postOwners returns for each existing post row what it belongs to, a folder or a post ("" when nothing yet).
func (s *store) postOwners(ctx context.Context, ids []uint64) (map[uint64]string, error) {
	return s.keys(ctx, `SELECT id, COALESCE(folder_id, edit_of, '') FROM posts WHERE id IN `, ids)
}

// coverKeys returns the current cover key of each existing video ("" when none).
func (s *store) coverKeys(ctx context.Context, ids []uint64) (map[uint64]string, error) {
	return s.keys(ctx, `SELECT id, COALESCE(cover_key, '') FROM videos WHERE id IN `, ids)
}

// keys runs q, a query of (id, key) ending in "IN ", over ids in batches; absent ids are missing from the map.
func (s *store) keys(ctx context.Context, q string, ids []uint64) (map[uint64]string, error) {
	out := map[uint64]string{}
	for len(ids) > 0 {
		n := min(len(ids), 500)
		rows, err := s.db.QueryContext(ctx, q+`(`+placeholders(n)+`)`, anys(ids[:n])...)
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

// mediaSize is one entry of posts.media_sizes. Hash is of the file before it is encrypted: an edit gives every file a new
// name, and this is how the review tells which of them are new.
type mediaSize struct {
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Hash   string `json:"hash"`
}

// fileHash is the first half of a SHA-256: long enough to tell files apart, and nobody gains by making two alike.
func fileHash(r io.Reader) (string, error) {
	h := sha256.New()
	_, err := io.Copy(h, r)
	return hex.EncodeToString(h.Sum(nil)[:16]), err
}

var errBrokenPost = errors.New("media_sizes does not fit media_count")

// recordImage writes down the image just stored in its slot of media_sizes, whose nulls are the images still missing. The
// post's row lock serialises images finishing together, so none overwrites another's and exactly one of them finds the
// post complete, and says so (1 -> 4) in the same UPDATE (rule TestRule_PostComplete). In any other status the entry is
// written too: the file is stored already, maybe over an older one of the same slot, and the entry has to go by it.
// recordImage returns the status it found, 0 when the post is gone.
func (s *store) recordImage(ctx context.Context, id uint64, slot int, size mediaSize) (status int, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT status, media_sizes FROM posts WHERE id = ? FOR UPDATE`, id).Scan(&status, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var sizes []*mediaSize
	if err := json.Unmarshal(raw, &sizes); err != nil {
		return status, err
	}
	if slot >= len(sizes) {
		return status, errBrokenPost
	}
	sizes[slot] = &size
	b, err := json.Marshal(sizes)
	if err != nil {
		return status, err
	}
	set, args := `media_sizes = ?`, []any{string(b)}
	if status == postUploading && !slices.Contains(sizes, nil) {
		set += `, status = ?`
		args = append(args, postComplete)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE posts SET `+set+` WHERE id = ? AND status = ?`, append(args, id, status)...); err != nil {
		return status, err
	}
	return status, tx.Commit()
}
