-- v1.13 and v1.15: review before anything is shown, and three back offices with a second step at login. Never deployed,
-- so no row needs converting, and v1.15 changed this file instead of adding one.
-- What admins and reviewers log in with is the same seven columns as for KOLs, so one set of statements serves both.
ALTER TABLE kols
  ADD COLUMN totp_secret   VARBINARY(64)   NULL,
  ADD COLUMN totp_step     BIGINT UNSIGNED NOT NULL DEFAULT 0,
  ADD COLUMN stopped       BOOLEAN         NOT NULL DEFAULT FALSE,
  ADD COLUMN last_login_at DATETIME        NULL;

CREATE TABLE staff (
  id            BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  account       VARCHAR(64)     CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_bin NOT NULL,
  password_hash VARCHAR(100)    NOT NULL,
  token_hash    BINARY(32)      NULL,
  totp_secret   VARBINARY(64)   NULL,
  totp_step     BIGINT UNSIGNED NOT NULL DEFAULT 0,
  stopped       BOOLEAN         NOT NULL DEFAULT FALSE,
  last_login_at DATETIME        NULL,
  name          VARCHAR(32)     NOT NULL,
  admin         BOOLEAN         NOT NULL,
  created_at    DATETIME        NOT NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_account (account),
  UNIQUE KEY uk_token_hash (token_hash)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

ALTER TABLE follows
  ADD COLUMN seen_at DATETIME NOT NULL,
  DROP INDEX idx_kol,
  ADD INDEX idx_kol (kol_id, created_at);
ALTER TABLE user_saves
  DROP INDEX idx_folder,
  ADD INDEX idx_folder (folder_id, saved_at);

-- sent_at: its KOL has sent the folder in, then. published_at: when that was done the time the video passed.
ALTER TABLE folders
  ADD COLUMN sent_at DATETIME NULL,
  ADD INDEX idx_sent_at (sent_at);
ALTER TABLE videos
  ADD COLUMN reason       VARCHAR(50) NULL,
  ADD COLUMN published_at DATETIME    NULL;

-- rank_at is the order of 推荐. A generated column: whoever changes the grade or the time need not think of it.
ALTER TABLE posts
  ADD COLUMN grade   TINYINT     NULL,
  ADD COLUMN reason  VARCHAR(50) NULL,
  ADD COLUMN rank_at DATETIME AS (published_at + INTERVAL (CASE grade WHEN 1 THEN 12 WHEN 2 THEN 6 ELSE 0 END) HOUR) STORED,
  DROP INDEX idx_feed,
  ADD INDEX idx_feed (status, rank_at, id);

CREATE TABLE verdicts (
  id         BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  folder_id  BIGINT UNSIGNED NOT NULL,
  kol_id     BIGINT UNSIGNED NOT NULL,
  staff_id   BIGINT UNSIGNED NOT NULL,
  kind       TINYINT         NOT NULL,
  grade      TINYINT         NOT NULL,
  reason     VARCHAR(50)     NULL,
  text       VARCHAR(2000)   NOT NULL,
  media      JSON            NULL,
  videos     JSON            NULL,
  sent_at    DATETIME        NOT NULL,
  created_at DATETIME        NOT NULL,
  PRIMARY KEY (id),
  KEY idx_folder (folder_id, id),
  KEY idx_kind (kind, sent_at),
  KEY idx_kol (kol_id, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE logs (
  id         BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  staff_id   BIGINT UNSIGNED NULL,
  what       VARCHAR(255)    NOT NULL,
  created_at DATETIME        NOT NULL,
  PRIMARY KEY (id),
  KEY idx_staff (staff_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
