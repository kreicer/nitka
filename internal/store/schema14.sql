-- A user card: who the person is, for people and agents reading the wiki.
ALTER TABLE users
    ADD COLUMN name  text NOT NULL DEFAULT '',
    ADD COLUMN job   text NOT NULL DEFAULT '',
    ADD COLUMN about text NOT NULL DEFAULT '';
