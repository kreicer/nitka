ALTER TABLE pages ADD COLUMN status text NOT NULL DEFAULT '';

-- Existing rows have no status: reprocess every space from scratch.
UPDATE spaces SET last_processed = '';

-- Personal keys for agents (MCP). Only the hash of a key is kept.
CREATE TABLE api_keys (
    id           bigserial PRIMARY KEY,
    space_id     bigint NOT NULL REFERENCES spaces (id),
    user_id      bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name         text NOT NULL,
    token_hash   text NOT NULL UNIQUE,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz
);
