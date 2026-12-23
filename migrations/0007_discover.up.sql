-- v1.9: what the 发现 and 网盘 pages need.
-- user_saves: saving a folder again moves it to the first place, so the time is that of the last save and
-- the column says so. seen_at is when the user last opened the folder; saves made before this version count
-- as opened now, or every one of them would show an update.
ALTER TABLE user_saves
  RENAME COLUMN created_at TO saved_at,
  RENAME INDEX idx_user_created TO idx_user_saved,
  ADD COLUMN pinned  BOOLEAN  NOT NULL DEFAULT FALSE,
  ADD COLUMN seen_at DATETIME NOT NULL DEFAULT (UTC_TIMESTAMP());
ALTER TABLE user_saves ALTER COLUMN seen_at DROP DEFAULT;

-- When the video became playable. created_at is the nearest known time for those that already are.
ALTER TABLE videos ADD COLUMN ready_at DATETIME NULL;
UPDATE videos SET ready_at = created_at WHERE status = 3;

-- The size of every media file, null until it is processed; the default is right for a post without media.
ALTER TABLE posts ADD COLUMN media_sizes JSON NOT NULL DEFAULT (JSON_ARRAY());
