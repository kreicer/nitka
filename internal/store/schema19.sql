-- Two-factor sign-in with an authenticator app. Secrets are sealed with the
-- wiki key; totp_pending holds one being set up until a code confirms it, and
-- totp_step is the last step whose code was used, so that a code works once.
ALTER TABLE users
    ADD COLUMN totp_secret  bytea,
    ADD COLUMN totp_pending bytea,
    ADD COLUMN totp_step    bigint NOT NULL DEFAULT 0;

-- One-time backup codes, hashed.
CREATE TABLE backup_codes (
    user_id   bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    code_hash text NOT NULL,
    PRIMARY KEY (user_id, code_hash)
);

-- A sign-in that passed the password and waits for the code.
CREATE TABLE login_challenges (
    token_hash text PRIMARY KEY,
    user_id    bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    space_id   bigint NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL
);

-- From this moment members must sign in with two factors; NULL: not required.
ALTER TABLE spaces ADD COLUMN require_2fa_from timestamptz;
