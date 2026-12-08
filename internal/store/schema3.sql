-- An unsaved web edit. page_id '' is never used: new pages are created first.
CREATE TABLE drafts (
    space_id    bigint NOT NULL REFERENCES spaces (id),
    page_id     text NOT NULL,
    user_id     bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    base_commit text NOT NULL,
    content     jsonb NOT NULL,
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (space_id, page_id, user_id)
);

-- A save that could not be merged. ours is the user's version; the wiki keeps
-- the version at theirs_commit until the user resolves it.
CREATE TABLE conflicts (
    space_id      bigint NOT NULL REFERENCES spaces (id),
    page_id       text NOT NULL,
    user_id       bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    base_commit   text NOT NULL,
    theirs_commit text NOT NULL,
    ours          jsonb NOT NULL,
    fields        text[] NOT NULL,
    body          boolean NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (space_id, page_id, user_id)
);

-- Notifications for page authors. The key makes processing idempotent: the
-- same dependency change of the same page is reported once.
CREATE TABLE inbox (
    id         bigserial PRIMARY KEY,
    space_id   bigint NOT NULL REFERENCES spaces (id),
    login      text NOT NULL,
    page_id    text NOT NULL,
    dep_id     text NOT NULL,
    state      text NOT NULL,
    dedup_key  text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    read_at    timestamptz,
    UNIQUE (space_id, dedup_key)
);

CREATE INDEX inbox_login ON inbox (space_id, login, created_at DESC);
