CREATE TABLE kols (
  id            BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  account       VARCHAR(64)     NOT NULL,
  password_hash VARCHAR(100)    NOT NULL,
  token_hash    BINARY(32)      NULL,
  name          VARCHAR(32)     NOT NULL,
  bio           VARCHAR(500)    NOT NULL DEFAULT '',
  avatar_key    VARCHAR(32)     NULL,
  fans_base     INT UNSIGNED    NOT NULL DEFAULT 0,
  created_at    DATETIME        NOT NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_account (account),
  UNIQUE KEY uk_token_hash (token_hash)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE folders (
  id         BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  kol_id     BIGINT UNSIGNED NOT NULL,
  name       VARCHAR(64)     NOT NULL,
  created_at DATETIME        NOT NULL,
  PRIMARY KEY (id),
  KEY idx_kol (kol_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE videos (
  id           BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  folder_id    BIGINT UNSIGNED NOT NULL,
  title        VARCHAR(128)    NOT NULL,
  status       TINYINT         NOT NULL,
  size_bytes   BIGINT UNSIGNED NOT NULL,
  duration_sec INT UNSIGNED    NULL,
  enc_key      VARBINARY(64)   NULL,
  playlist     MEDIUMTEXT      NULL,
  created_at   DATETIME        NOT NULL,
  PRIMARY KEY (id),
  KEY idx_folder_id (folder_id, id),
  KEY idx_status (status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE posts (
  id           BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  kol_id       BIGINT UNSIGNED NOT NULL,
  folder_id    BIGINT UNSIGNED NOT NULL,
  text         VARCHAR(2000)   NOT NULL,
  media_type   TINYINT         NOT NULL,
  media_count  TINYINT         NOT NULL,
  status       TINYINT         NOT NULL,
  published_at DATETIME        NULL,
  created_at   DATETIME        NOT NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_folder (folder_id),
  KEY idx_feed (status, published_at, id),
  KEY idx_kol_feed (kol_id, status, published_at, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE user_saves (
  user_id    BIGINT UNSIGNED NOT NULL,
  folder_id  BIGINT UNSIGNED NOT NULL,
  created_at DATETIME        NOT NULL,
  PRIMARY KEY (user_id, folder_id),
  KEY idx_folder (folder_id),
  KEY idx_user_created (user_id, created_at, folder_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
