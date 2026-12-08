-- Sending the wiki to an outside git repository. Token and SSH key are sealed
-- with the key file of the wiki. An empty url means sending is off; the SSH
-- key stays so the deploy key added on the git host keeps working.
CREATE TABLE git_remotes (
    space_id      bigint PRIMARY KEY REFERENCES spaces(id) ON DELETE CASCADE,
    url           text NOT NULL DEFAULT '',
    auth          text NOT NULL DEFAULT 'https' CHECK (auth IN ('https', 'ssh')),
    username      text NOT NULL DEFAULT '',
    token         bytea,
    ssh_key       bytea,
    ssh_public    text NOT NULL DEFAULT '',
    synced_commit text NOT NULL DEFAULT '',
    synced_at     timestamptz,
    sync_error    text NOT NULL DEFAULT '',
    failures      integer NOT NULL DEFAULT 0,
    failed_commit text NOT NULL DEFAULT '',
    next_attempt  timestamptz,
    checked_at    timestamptz,
    check_error   text NOT NULL DEFAULT ''
);
