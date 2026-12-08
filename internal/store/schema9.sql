-- Attachments belong to the space; pages only link to them. The bytes live in
-- S3 under "<space_id>/<id>". The same content is kept once per space.
-- unused_since is set while no page, draft or conflict links to the file;
-- after 30 days such a file is deleted.
CREATE TABLE files (
    id           uuid PRIMARY KEY,
    space_id     bigint NOT NULL REFERENCES spaces (id),
    sha256       text NOT NULL,
    name         text NOT NULL,
    mime         text NOT NULL,
    size         bigint NOT NULL,
    uploaded_by  bigint REFERENCES users (id) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    unused_since timestamptz DEFAULT now(),
    UNIQUE (space_id, sha256)
);

-- Files the current version of each page links to; derived from git.
CREATE TABLE file_refs (
    space_id bigint NOT NULL,
    page_id  text NOT NULL,
    file_id  uuid NOT NULL,
    PRIMARY KEY (space_id, page_id, file_id),
    FOREIGN KEY (space_id, page_id) REFERENCES pages (space_id, id) ON DELETE CASCADE
);

CREATE INDEX file_refs_file ON file_refs (space_id, file_id);
