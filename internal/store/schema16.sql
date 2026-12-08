-- Where attachments of a space live: the built-in storage of the server or an
-- external S3 the admin set up. The secret key is sealed with the wiki key.
-- moving_to is set while files are copied to the other storage.
CREATE TABLE file_storage (
    space_id   bigint PRIMARY KEY REFERENCES spaces(id) ON DELETE CASCADE,
    active     text NOT NULL DEFAULT 'builtin' CHECK (active IN ('builtin', 'external')),
    url        text NOT NULL DEFAULT '',
    region     text NOT NULL DEFAULT '',
    bucket     text NOT NULL DEFAULT '',
    access_key text NOT NULL DEFAULT '',
    secret_key bytea,
    moving_to  text CHECK (moving_to IN ('builtin', 'external')),
    moved      integer NOT NULL DEFAULT 0,
    to_move    integer NOT NULL DEFAULT 0,
    move_error text NOT NULL DEFAULT '',
    moved_at   timestamptz
);
