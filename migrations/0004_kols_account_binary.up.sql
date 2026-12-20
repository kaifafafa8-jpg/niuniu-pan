-- KOL accounts match exactly: with the default accent- and case-insensitive collation, spellings of one
-- account would share its login, and the login limiter would reveal which accounts exist. NO PAD, so
-- trailing spaces do not match either (utf8mb4_bin is PAD SPACE).
ALTER TABLE kols MODIFY account VARCHAR(64) NOT NULL COLLATE utf8mb4_0900_bin;
