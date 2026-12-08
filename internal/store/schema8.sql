-- One-time links an admin hands out by hand: an invite (with the role the new
-- member gets) or a password reset (for an existing user). Only the hash of
-- the token is kept.
CREATE TABLE links (
    id         bigserial PRIMARY KEY,
    token_hash text NOT NULL UNIQUE,
    space_id   bigint NOT NULL REFERENCES spaces (id),
    kind       text NOT NULL CHECK (kind IN ('invite', 'reset')),
    role       text NOT NULL DEFAULT '' CHECK (role IN ('', 'reader', 'editor', 'admin')),
    user_id    bigint REFERENCES users (id) ON DELETE CASCADE,
    created_by bigint REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    CHECK ((kind = 'invite') = (role <> '' AND user_id IS NULL))
);
