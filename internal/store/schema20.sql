-- What admins did and what changed in the access of accounts. Logins are kept
-- as they were: members may be renamed or removed later.
CREATE TABLE audit_log (
    id bigserial PRIMARY KEY,
    space_id bigint NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    at timestamptz NOT NULL DEFAULT now(),
    actor text NOT NULL,
    action text NOT NULL,
    target text NOT NULL DEFAULT '',
    detail text NOT NULL DEFAULT '',
    ip text NOT NULL DEFAULT ''
);
CREATE INDEX audit_log_space ON audit_log (space_id, id DESC);

-- Days the log is kept; NULL keeps it forever.
ALTER TABLE spaces ADD COLUMN audit_days integer DEFAULT 365;
