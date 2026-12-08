-- Backups of the whole server: one row of settings and the last result.
CREATE TABLE backup_settings (
    id         boolean PRIMARY KEY DEFAULT true CHECK (id),
    schedule   text NOT NULL DEFAULT 'daily' CHECK (schedule IN ('off', 'daily', 'weekly')),
    hour       integer NOT NULL DEFAULT 3 CHECK (hour BETWEEN 0 AND 23),
    keep       integer NOT NULL DEFAULT 7 CHECK (keep BETWEEN 1 AND 365),
    since      timestamptz NOT NULL DEFAULT now(),
    last_at    timestamptz,
    last_file  text NOT NULL DEFAULT '',
    last_size  bigint NOT NULL DEFAULT 0,
    last_error text NOT NULL DEFAULT '',
    failed_at  timestamptz
);
INSERT INTO backup_settings DEFAULT VALUES;
