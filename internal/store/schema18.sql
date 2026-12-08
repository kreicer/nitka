-- Keys may write: read and write, or read only (every key made before this).
ALTER TABLE api_keys ADD COLUMN can_write boolean NOT NULL DEFAULT false;
