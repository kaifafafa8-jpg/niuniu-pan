// Package posts holds the one posts transaction that both the API and the transcoder run.
package posts

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Replace publishes an edit row (a posts row with edit_of) in place of its post, in one transaction: the
// post is deleted, and the edit row takes its folder and its pin and becomes published. from is the status
// the edit row must still have. It returns the replaced post's id, whose media the caller then deletes; 0
// means that nothing changed, because the edit row or the post is gone or the status is another.
//
// The post is locked first and through its folder, the order in which edits, deletes and saves lock too
// (concurrency rule 4).
func Replace(ctx context.Context, db *sql.DB, editID uint64, from int, now time.Time) (uint64, error) {
	var postID, folderID uint64
	err := db.QueryRowContext(ctx,
		`SELECT p.id, p.folder_id FROM posts e JOIN posts p ON p.id = e.edit_of WHERE e.id = ?`, editID).Scan(&postID, &folderID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var live, pinnedAt uint64
	err = tx.QueryRowContext(ctx, `SELECT id, pinned_at FROM posts WHERE folder_id = ? FOR UPDATE`, folderID).Scan(&live, &pinnedAt)
	if errors.Is(err, sql.ErrNoRows) || err == nil && live != postID {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var status int
	err = tx.QueryRowContext(ctx, `SELECT status FROM posts WHERE id = ? FOR UPDATE`, editID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) || err == nil && status != from {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM posts WHERE id = ?`, postID); err != nil {
		return 0, err
	}
	const published = 5
	if _, err := tx.ExecContext(ctx,
		`UPDATE posts SET status = ?, published_at = ?, folder_id = ?, edit_of = NULL, pinned_at = ? WHERE id = ?`,
		published, now, folderID, pinnedAt, editID); err != nil {
		return 0, err
	}
	return postID, tx.Commit()
}
