-- KOL accounts match exactly: with the default accent- and case-insensitive collation, spellings of one
-- account would share its login, and the login limiter would reveal which accounts exist.
ALTER TABLE kols MODIFY account VARCHAR(64) NOT NULL COLLATE utf8mb4_bin;
