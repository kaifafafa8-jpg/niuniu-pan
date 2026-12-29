package transcode

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
)

// Statuses this process gives, or looks for (contract tables videos and versions). It knows nothing of reviews: that a file is
// done is all it says, and the API works out the rest.
const (
	videoUploading = 1
	videoQueued    = 2
	videoFailed    = 4
	videoFresh     = 5
	videoRefused   = 6

	versionUploading  = 1
	versionProcessing = 2
	versionFailed     = 3
	versionComplete   = 4
)

// rowUploading and rowQueued are the statuses both tables share, for code that handles either (a job).
const (
	rowUploading = 1
	rowQueued    = 2
)

// store is the transcoder's SQL. Its database account may only SELECT and UPDATE videos and versions, and two columns of kols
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
// table is "videos" or "versions", never input.
func (s *store) transition(ctx context.Context, table string, id uint64, from, to int, set string, args ...any) (bool, error) {
	q := `UPDATE ` + table + ` SET status = ?` + set + ` WHERE id = ? AND status = ?`
	res, err := s.db.ExecContext(ctx, q, append(append([]any{to}, args...), id, from)...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// queued lists the queue: videos of folders and films of posts in status 2.
func (s *store) queued(ctx context.Context) ([]job, error) {
	videos, err := s.ids(ctx, `SELECT id FROM videos WHERE status = ? ORDER BY id LIMIT 100`, videoQueued)
	if err != nil {
		return nil, err
	}
	films, err := s.ids(ctx, `SELECT id FROM versions WHERE status = ? ORDER BY id LIMIT 100`, versionProcessing)
	if err != nil {
		return nil, err
	}
	var out []job
	for _, id := range films {
		out = append(out, job{post: true, id: id}) // first: a film is at most 50MB
	}
	for _, id := range videos {
		out = append(out, job{id: id})
	}
	return out, nil
}

// version is what an upload to a post needs to know of the version it is for; status 0 means there is no such version.
type version struct {
	postID            uint64
	status, mediaType int
	files             media.Files // nil where one has not arrived
}

func (s *store) version(ctx context.Context, id uint64) (version, error) {
	var v version
	err := s.db.QueryRowContext(ctx, `SELECT post_id, status, media_type, media FROM versions WHERE id = ?`, id).Scan(&v.postID, &v.status, &v.mediaType, &v.files)
	if errors.Is(err, sql.ErrNoRows) {
		return version{}, nil
	}
	return v, err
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
// gone or was refused. The read and the write share a row lock, so the old key returned is the one actually replaced.
func (s *store) switchCover(ctx context.Context, videoID uint64, key string) (old *string, found bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `SELECT cover_key FROM videos WHERE id = ? AND status <> ? FOR UPDATE`, videoID, videoRefused).Scan(&old)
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

// expireUploads fails videos and versions that began to wait for their files at before or earlier. It reads
// their ids without locking, then fails them one by one through transition, by primary key. A single
// UPDATE ... WHERE status = ? locks the status index entries first and the rows second (or, in a small
// table, every row of a full primary-key scan), the reverse of the transcoder's updates and of deleting
// a post (row first, then its index entries): the two deadlocked and MySQL rolled one of them
// back. One row per statement holds nothing while it waits.
func (s *store) expireUploads(ctx context.Context, before time.Time) (int64, error) {
	var total int64
	for _, q := range []struct {
		table             string
		uploading, failed int
	}{{"videos", videoUploading, videoFailed}, {"versions", versionUploading, versionFailed}} {
		ids, err := s.ids(ctx, `SELECT id FROM `+q.table+` WHERE status = ? AND created_at <= ?`, q.uploading, before)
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

// statuses returns the status of each existing id of table ("videos" or "versions"); absent ids are missing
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

// postFiles returns the objects that the versions of these posts name.
func (s *store) postFiles(ctx context.Context, ids []uint64) (map[string]bool, error) {
	out := map[string]bool{}
	for len(ids) > 0 {
		n := min(len(ids), 500)
		rows, err := s.db.QueryContext(ctx, `SELECT post_id, media FROM versions WHERE post_id IN (`+placeholders(n)+`)`, anys(ids[:n])...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id uint64
			var files media.Files
			if err := rows.Scan(&id, &files); err != nil {
				rows.Close()
				return nil, err
			}
			for _, key := range files.Keys() {
				for _, object := range media.PostObjects(id, key) {
					out[object] = true
				}
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		ids = ids[n:]
	}
	return out, nil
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

// fill puts a picture that is stored into its place in a version (contract "填一个位置"). The row lock serialises pictures that
// finish together, so none overwrites another's and exactly one of them finds the version complete, and says so (1 -> 4) in
// the same UPDATE. The first file stays: one that is there already is never replaced.
func (s *store) fill(ctx context.Context, id uint64, slot int, file media.File) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var status int
	var files media.Files
	err = tx.QueryRowContext(ctx, `SELECT status, media FROM versions WHERE id = ? FOR UPDATE`, id).Scan(&status, &files)
	if errors.Is(err, sql.ErrNoRows) {
		return errNotFound
	}
	if err != nil {
		return err
	}
	if !(version{status: status, mediaType: media.PostImages, files: files}).takes(slot) {
		return errState
	}
	files[slot] = &file
	if status == versionUploading && !slices.Contains(files, nil) {
		status = versionComplete
	}
	if _, err := tx.ExecContext(ctx, `UPDATE versions SET status = ?, media = ? WHERE id = ?`, status, files, id); err != nil {
		return err
	}
	return tx.Commit()
}

// takes says whether a version still takes a file in this place. One bad picture fails the version, but not the other
// pictures chosen with it: they are kept, and the KOL only chooses the bad one again.
func (v version) takes(slot int) bool {
	return v.files[slot] == nil && (v.status == versionUploading || v.status == versionFailed && v.mediaType == media.PostImages)
}
