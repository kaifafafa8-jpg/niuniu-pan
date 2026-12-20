CREATE TABLE follows (
  user_id    BIGINT UNSIGNED NOT NULL,
  kol_id     BIGINT UNSIGNED NOT NULL,
  created_at DATETIME        NOT NULL,
  PRIMARY KEY (user_id, kol_id),
  KEY idx_kol (kol_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
