-- v1.12: which domain of each kind is in use, the help mailbox and the signed list phones keep. A table, because
-- a switch must work without a restart and outlive one, and the version inside the list may only grow.
-- One row, id 1, made by "admin domain set". Hosts are stored without https://.
CREATE TABLE domains (
  id          TINYINT UNSIGNED NOT NULL,
  drive_host  VARCHAR(255)     NOT NULL,
  find_host   VARCHAR(255)     NOT NULL,
  static_host VARCHAR(255)     NOT NULL,
  video_host  VARCHAR(255)     NOT NULL,
  mail        VARCHAR(255)     NOT NULL,
  list        VARCHAR(2048)    NOT NULL DEFAULT '',
  PRIMARY KEY (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
