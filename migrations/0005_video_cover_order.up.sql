-- v1.5: the KOL's order of a folder's videos and their covers. Existing videos keep position 0, so they
-- sort by id as before; new ones go after them. status stays out of the index: the transcoder changes it
-- often, and an index holding it would make every status update lock index entries that deleting a
-- folder, which locks the folder's videos through this index, takes in the other order: a deadlock.
ALTER TABLE videos
  ADD COLUMN position  INT UNSIGNED NOT NULL DEFAULT 0,
  ADD COLUMN cover_key VARCHAR(32)  NULL,
  DROP INDEX idx_folder_id,
  ADD INDEX idx_folder_order (folder_id, position, id);
