CREATE TABLE users (
  id                BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  recovery_hash     BINARY(32)      NOT NULL,
  session_hash      BINARY(32)      NULL,
  status            TINYINT         NOT NULL DEFAULT 1,
  member_expires_at DATETIME        NULL,
  created_at        DATETIME        NOT NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_recovery_hash (recovery_hash),
  UNIQUE KEY uk_session_hash (session_hash)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
