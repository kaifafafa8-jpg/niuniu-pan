-- v1.8: editing and pinning posts. A row with edit_of is a new version of that post, not published yet; it
-- has no folder until it replaces the post. edit_of is not UNIQUE: deleting and re-inserting the same value
-- takes gap locks in a unique index, and edits and replacements of neighbouring posts then deadlock
-- (concurrency rule 4 keeps it to one row per post). pinned_at is in microseconds, 0 when not pinned: not a DATETIME, which
-- counts whole seconds, and never NULL, which would need a branch of its own in the feed's cursor.
ALTER TABLE posts
  MODIFY folder_id BIGINT UNSIGNED NULL,
  ADD COLUMN edit_of   BIGINT UNSIGNED NULL,
  ADD COLUMN pinned_at BIGINT UNSIGNED NOT NULL DEFAULT 0,
  ADD INDEX idx_edit_of (edit_of),
  DROP INDEX idx_kol_feed,
  ADD INDEX idx_kol_feed (kol_id, status, pinned_at, published_at, id);
