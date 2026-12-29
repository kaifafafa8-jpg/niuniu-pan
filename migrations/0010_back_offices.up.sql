-- v1.13 and v1.15: review before anything is shown, and three back offices with a second step at login. v1.15 changed this
-- file instead of adding one: it had never run anywhere.
-- What admins and reviewers log in with is the same seven columns as for KOLs, so one set of statements serves both.
ALTER TABLE kols
  ADD COLUMN totp_secret   VARBINARY(64)   NULL,
  ADD COLUMN totp_step     BIGINT UNSIGNED NOT NULL DEFAULT 0,
  ADD COLUMN stopped       BOOLEAN         NOT NULL DEFAULT FALSE,
  ADD COLUMN last_login_at DATETIME        NULL,
  ADD COLUMN hide_posts    BOOLEAN         NOT NULL DEFAULT FALSE;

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
  ADD COLUMN seen_at DATETIME(6) NOT NULL,
  DROP INDEX idx_kol,
  ADD INDEX idx_kol (kol_id, created_at);

-- v1.15: a post and its folder are one row, and what a KOL writes is a row of its own. Nothing was ever deployed, so the
-- old tables are thrown away.
DROP TABLE folders, posts, videos, user_saves;

-- online, listed and rank_at are generated: whoever changes what they come from need not think of them.
CREATE TABLE posts (
  id           BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  kol_id       BIGINT UNSIGNED NOT NULL,
  client_key   CHAR(32)        CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  folder_name  VARCHAR(64)     NOT NULL,
  live_id      BIGINT UNSIGNED NULL,
  draft_id     BIGINT UNSIGNED NULL,
  sent_at      DATETIME(6)     NULL,
  reason       VARCHAR(50)     NULL,
  down_reason  VARCHAR(50)     NULL,
  hidden       BOOLEAN         NOT NULL DEFAULT FALSE,
  grade        TINYINT         NULL,
  published_at DATETIME(6)     NULL,
  pinned_at    BIGINT UNSIGNED NOT NULL DEFAULT 0,
  created_at   DATETIME        NOT NULL,
  online       BOOLEAN         AS (live_id IS NOT NULL AND down_reason IS NULL) STORED NOT NULL,
  listed       BOOLEAN         AS (online AND NOT hidden) STORED NOT NULL,
  rank_at      DATETIME(6)     AS (published_at + INTERVAL (CASE grade WHEN 1 THEN 12 WHEN 2 THEN 6 ELSE 0 END) HOUR) STORED,
  PRIMARY KEY (id),
  UNIQUE KEY uk_client_key (kol_id, client_key),
  KEY idx_sent_at (sent_at),
  KEY idx_feed (listed, rank_at, id, kol_id),
  KEY idx_kol_feed (kol_id, listed, pinned_at, published_at, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE versions (
  id         BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  post_id    BIGINT UNSIGNED NOT NULL,
  text       VARCHAR(2000)   NOT NULL,
  media_type TINYINT         NOT NULL,
  media      JSON            NOT NULL,
  status     TINYINT         NOT NULL,
  created_at DATETIME        NOT NULL,
  PRIMARY KEY (id),
  KEY idx_post (post_id),
  KEY idx_status (status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- status stays out of idx_post_order: the transcoder changes it often, and every change would then lock entries of the
-- index that a write through that index takes in the other order, a deadlock.
CREATE TABLE videos (
  id           BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  post_id      BIGINT UNSIGNED NOT NULL,
  kol_id       BIGINT UNSIGNED NOT NULL,
  client_key   CHAR(32)        CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  title        VARCHAR(128)    NOT NULL,
  status       TINYINT         NOT NULL,
  reason       VARCHAR(50)     NULL,
  size_bytes   BIGINT UNSIGNED NOT NULL,
  duration_sec INT UNSIGNED    NULL,
  enc_key      VARBINARY(64)   NULL,
  playlist     MEDIUMTEXT      NULL,
  position     INT UNSIGNED    NOT NULL DEFAULT 0,
  cover_key    VARCHAR(32)     NULL,
  ready_at     DATETIME(6)     NULL,
  created_at   DATETIME        NOT NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_client_key (post_id, client_key),
  KEY idx_post_order (post_id, position, id),
  KEY idx_kol_ready (kol_id, ready_at),
  KEY idx_status (status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE user_saves (
  user_id  BIGINT UNSIGNED NOT NULL,
  post_id  BIGINT UNSIGNED NOT NULL,
  saved_at DATETIME        NOT NULL,
  pinned   BOOLEAN         NOT NULL DEFAULT FALSE,
  seen_at  DATETIME(6)     NOT NULL,
  PRIMARY KEY (user_id, post_id),
  KEY idx_post (post_id, saved_at),
  KEY idx_user_saved (user_id, saved_at, post_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE verdicts (
  id         BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  post_id    BIGINT UNSIGNED NOT NULL,
  kol_id     BIGINT UNSIGNED NOT NULL,
  staff_id   BIGINT UNSIGNED NOT NULL,
  action     TINYINT         NOT NULL,
  grade      TINYINT         NULL,
  reason     VARCHAR(50)     NULL,
  text       VARCHAR(2000)   NOT NULL,
  videos     JSON            NULL,
  media_type TINYINT         NULL,
  media      JSON            NULL,
  sent_at    DATETIME(6)     NULL,
  stamp      BINARY(8)       NULL,
  undone_at  DATETIME        NULL,
  undone_by  BIGINT UNSIGNED NULL,
  created_at DATETIME        NOT NULL,
  PRIMARY KEY (id),
  KEY idx_post (post_id, id),
  KEY idx_kol (kol_id, created_at),
  KEY idx_action (action, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE logs (
  id         BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  staff_id   BIGINT UNSIGNED NULL,
  what       VARCHAR(255)    NOT NULL,
  created_at DATETIME        NOT NULL,
  PRIMARY KEY (id),
  KEY idx_staff (staff_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
