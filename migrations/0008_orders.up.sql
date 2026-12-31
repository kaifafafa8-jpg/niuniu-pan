-- v1.10: orders for a membership; v1.17: and for the folder of a paid post. A row is written before the user can pay, so
-- money that comes in always finds its order. days (NULL: a folder) and fen (the price in 分, 1/100 yuan) are what was sold
-- then; a new price later does not change them. post_id is the post that the money is counted for.
CREATE TABLE orders (
  id         BIGINT UNSIGNED   NOT NULL AUTO_INCREMENT,
  user_id    BIGINT UNSIGNED   NOT NULL,
  days       SMALLINT UNSIGNED NULL,
  post_id    BIGINT UNSIGNED   NULL,
  fen        INT UNSIGNED      NOT NULL,
  status     TINYINT           NOT NULL DEFAULT 1,
  created_at DATETIME          NOT NULL,
  PRIMARY KEY (id),
  KEY idx_user_post (user_id, post_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
