CREATE EXTENSION IF NOT EXISTS pg_trgm;

ALTER TABLE pages ADD COLUMN body_text text NOT NULL DEFAULT '';
ALTER TABLE pages ADD COLUMN search tsvector NOT NULL DEFAULT ''::tsvector;
CREATE INDEX pages_search ON pages USING gin (search);
CREATE INDEX pages_title_trgm ON pages USING gin (title gin_trgm_ops);
CREATE INDEX pages_body_trgm ON pages USING gin (body_text gin_trgm_ops);

-- Existing rows have no body_text: reprocess every space from scratch.
UPDATE spaces SET last_processed = '';

CREATE TABLE users (
    id            bigserial PRIMARY KEY,
    login         text NOT NULL UNIQUE,
    password_hash text NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE memberships (
    space_id bigint NOT NULL REFERENCES spaces (id),
    user_id  bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role     text NOT NULL CHECK (role IN ('reader', 'editor', 'admin')),
    PRIMARY KEY (space_id, user_id)
);

CREATE TABLE sessions (
    token_hash text PRIMARY KEY,
    user_id    bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    space_id   bigint NOT NULL REFERENCES spaces (id),
    expires_at timestamptz NOT NULL
);
