package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// Remote is the outside git repository a space is sent to. Token and SSHKey
// are sealed.
type Remote struct {
	URL          string
	Auth         string
	Username     string
	Token        []byte
	SSHKey       []byte
	SSHPublic    string
	SyncedCommit string
	SyncedAt     *time.Time
	SyncError    string
	Failures     int
	FailedCommit string
	NextAttempt  *time.Time
	CheckedAt    *time.Time
	CheckError   string
}

// GetRemote returns the remote of a space, or nil if it was never set up.
func GetRemote(ctx context.Context, db DB, space int64) (*Remote, error) {
	var r Remote
	err := db.QueryRow(ctx, `
		SELECT url, auth, username, token, ssh_key, ssh_public, synced_commit, synced_at, sync_error,
			failures, failed_commit, next_attempt, checked_at, check_error
		FROM git_remotes WHERE space_id = $1`, space).Scan(
		&r.URL, &r.Auth, &r.Username, &r.Token, &r.SSHKey, &r.SSHPublic, &r.SyncedCommit, &r.SyncedAt, &r.SyncError,
		&r.Failures, &r.FailedCommit, &r.NextAttempt, &r.CheckedAt, &r.CheckError)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &r, err
}

// SetRemoteKey stores a new SSH key pair.
func SetRemoteKey(ctx context.Context, db DB, space int64, sealed []byte, public string) error {
	_, err := db.Exec(ctx, `
		INSERT INTO git_remotes (space_id, ssh_key, ssh_public) VALUES ($1, $2, $3)
		ON CONFLICT (space_id) DO UPDATE SET ssh_key = EXCLUDED.ssh_key, ssh_public = EXCLUDED.ssh_public`,
		space, sealed, public)
	return err
}

// SetRemote saves where and how to send the space and forgets the previous
// results, so sending starts over. A nil token keeps the saved one.
func SetRemote(ctx context.Context, db DB, space int64, url, auth, username string, token []byte) error {
	_, err := db.Exec(ctx, `
		INSERT INTO git_remotes (space_id, url, auth, username, token) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (space_id) DO UPDATE SET
			url = EXCLUDED.url, auth = EXCLUDED.auth, username = EXCLUDED.username,
			token = COALESCE(EXCLUDED.token, git_remotes.token),
			synced_commit = '', synced_at = NULL, sync_error = '', failures = 0, failed_commit = '',
			next_attempt = NULL, checked_at = NULL, check_error = ''`,
		space, url, auth, username, token)
	return err
}

// TurnOffRemote stops sending and forgets the token; the SSH key stays.
func TurnOffRemote(ctx context.Context, db DB, space int64) error {
	_, err := db.Exec(ctx, `
		UPDATE git_remotes SET url = '', username = '', token = NULL,
			synced_commit = '', synced_at = NULL, sync_error = '', failures = 0, failed_commit = '',
			next_attempt = NULL, checked_at = NULL, check_error = ''
		WHERE space_id = $1`, space)
	return err
}

// RemoteSynced records a successful push of commit. A push also proves the
// connection works.
func RemoteSynced(ctx context.Context, db DB, space int64, url, commit string) error {
	_, err := db.Exec(ctx, `
		UPDATE git_remotes SET synced_commit = $3, synced_at = now(), sync_error = '', failures = 0,
			failed_commit = '', next_attempt = NULL, checked_at = now(), check_error = ''
		WHERE space_id = $1 AND url = $2`, space, url, commit)
	return err
}

// RemoteFailed records a failed push of commit; next is when to try again,
// nil for not until something changes.
func RemoteFailed(ctx context.Context, db DB, space int64, url, commit, msg string, next *time.Time) error {
	_, err := db.Exec(ctx, `
		UPDATE git_remotes SET sync_error = $4, failures = failures + 1, failed_commit = $3, next_attempt = $5
		WHERE space_id = $1 AND url = $2`, space, url, commit, msg, next)
	return err
}

// RemoteRetry lets the next push go at once, as after the first failure.
func RemoteRetry(ctx context.Context, db DB, space int64) error {
	_, err := db.Exec(ctx, `UPDATE git_remotes SET failures = 0, next_attempt = NULL WHERE space_id = $1`, space)
	return err
}

// RemoteChecked records a connection check; msg is empty when it worked.
func RemoteChecked(ctx context.Context, db DB, space int64, url, msg string) error {
	_, err := db.Exec(ctx, `
		UPDATE git_remotes SET checked_at = now(), check_error = $3 WHERE space_id = $1 AND url = $2`,
		space, url, msg)
	return err
}
