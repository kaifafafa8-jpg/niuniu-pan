-- v1.10: orders for a membership. A row is written before the user can pay, so money that comes in always
-- finds its order. days and fen (the price in 分, 1/100 yuan) are what was sold then; a new price later does
-- not change them.
CREATE TABLE orders (
  id         BIGINT UNSIGNED   NOT NULL AUTO_INCREMENT,
  user_id    BIGINT UNSIGNED   NOT NULL,
  days       SMALLINT UNSIGNED NOT NULL,
  fen        INT UNSIGNED      NOT NULL,
  status     TINYINT           NOT NULL DEFAULT 1,
  created_at DATETIME          NOT NULL,
  PRIMARY KEY (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
