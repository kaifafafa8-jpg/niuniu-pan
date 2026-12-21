-- v1.5: the KOL's order of a folder's videos and their covers. Existing videos keep position 0, so they
-- sort by id as before; new ones go after them. status sits before position in the index so the user's
-- list (status 3 only) and video_count read the index directly.
ALTER TABLE videos
  ADD COLUMN position  INT UNSIGNED NOT NULL DEFAULT 0,
  ADD COLUMN cover_key VARCHAR(32)  NULL,
  DROP INDEX idx_folder_id,
  ADD INDEX idx_folder_order (folder_id, status, position, id);
