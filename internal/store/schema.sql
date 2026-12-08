CREATE TABLE spaces (
    id             bigserial PRIMARY KEY,
    slug           text NOT NULL UNIQUE,
    repo_path      text NOT NULL,
    last_processed text NOT NULL DEFAULT ''
);

CREATE TABLE pages (
    space_id     bigint NOT NULL REFERENCES spaces (id),
    id           text NOT NULL,
    path         text NOT NULL,
    title        text NOT NULL,
    author       text NOT NULL,
    domain       text NOT NULL,
    freshness    text NOT NULL,
    summary      text NOT NULL,
    answers      text[] NOT NULL,
    content_hash text NOT NULL,
    is_stub      boolean NOT NULL,
    PRIMARY KEY (space_id, id),
    UNIQUE (space_id, path)
);

CREATE TABLE dependencies (
    space_id bigint NOT NULL,
    page_id  text NOT NULL,
    dep_id   text NOT NULL,
    reviewed text NOT NULL,
    state    text NOT NULL,
    PRIMARY KEY (space_id, page_id, dep_id),
    FOREIGN KEY (space_id, page_id) REFERENCES pages (space_id, id) ON DELETE CASCADE
);

CREATE INDEX dependencies_dep ON dependencies (space_id, dep_id);

-- Content hash of a page at a commit; '' means the page did not exist there.
-- Commits are immutable, so entries never go stale.
CREATE TABLE hash_at_commit (
    space_id bigint NOT NULL REFERENCES spaces (id),
    page_id  text NOT NULL,
    commit_id text NOT NULL,
    hash      text NOT NULL,
    PRIMARY KEY (space_id, page_id, commit_id)
);
