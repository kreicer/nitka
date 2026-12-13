package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// SetPendingTOTP keeps a sealed secret being set up until a code confirms it.
func SetPendingTOTP(ctx context.Context, db DB, userID int64, sealed []byte) error {
	_, err := db.Exec(ctx, `UPDATE users SET totp_pending = $2 WHERE id = $1`, userID, sealed)
	return err
}

// PendingTOTP returns the sealed secret being set up, or nil.
func PendingTOTP(ctx context.Context, db DB, userID int64) ([]byte, error) {
	var b []byte
	err := db.QueryRow(ctx, `SELECT totp_pending FROM users WHERE id = $1`, userID).Scan(&b)
	return b, err
}

// TOTP returns the sealed secret of a user, or nil when two-factor sign-in is off.
func TOTP(ctx context.Context, db DB, userID int64) ([]byte, error) {
	var b []byte
	err := db.QueryRow(ctx, `SELECT totp_secret FROM users WHERE id = $1`, userID).Scan(&b)
	return b, err
}

// EnableTOTP turns on the pending secret, notes the step of the code that
// confirmed it and replaces the backup codes. Call it in a transaction.
func EnableTOTP(ctx context.Context, db DB, userID, step int64, codeHashes []string) error {
	tag, err := db.Exec(ctx, `
		UPDATE users SET totp_secret = totp_pending, totp_pending = NULL, totp_step = $2
		WHERE id = $1 AND totp_pending IS NOT NULL`, userID, step)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errors.New("store: no pending secret")
	}
	return SetBackupCodes(ctx, db, userID, codeHashes)
}

// DisableTOTP turns two-factor sign-in off and drops the backup codes.
func DisableTOTP(ctx context.Context, db DB, userID int64) error {
	if _, err := db.Exec(ctx, `UPDATE users SET totp_secret = NULL, totp_pending = NULL WHERE id = $1`, userID); err != nil {
		return err
	}
	_, err := db.Exec(ctx, `DELETE FROM backup_codes WHERE user_id = $1`, userID)
	return err
}

// UseTOTPStep records that the code of a step was used; it reports false if
// that step or a later one was used already.
func UseTOTPStep(ctx context.Context, db DB, userID, step int64) (bool, error) {
	tag, err := db.Exec(ctx, `UPDATE users SET totp_step = $2 WHERE id = $1 AND totp_step < $2`, userID, step)
	return tag.RowsAffected() > 0, err
}

// SetBackupCodes replaces the backup codes of a user.
func SetBackupCodes(ctx context.Context, db DB, userID int64, codeHashes []string) error {
	if _, err := db.Exec(ctx, `DELETE FROM backup_codes WHERE user_id = $1`, userID); err != nil {
		return err
	}
	_, err := db.Exec(ctx, `INSERT INTO backup_codes (user_id, code_hash) SELECT $1, unnest($2::text[])`, userID, codeHashes)
	return err
}

// UseBackupCode uses up a backup code; it reports whether the user had it.
func UseBackupCode(ctx context.Context, db DB, userID int64, codeHash string) (bool, error) {
	tag, err := db.Exec(ctx, `DELETE FROM backup_codes WHERE user_id = $1 AND code_hash = $2`, userID, codeHash)
	return tag.RowsAffected() > 0, err
}

func BackupCodesLeft(ctx context.Context, db DB, userID int64) (int, error) {
	var n int
	err := db.QueryRow(ctx, `SELECT count(*) FROM backup_codes WHERE user_id = $1`, userID).Scan(&n)
	return n, err
}

// CreateChallenge stores a sign-in waiting for the code.
func CreateChallenge(ctx context.Context, db DB, tokenHash string, userID, space int64, expires time.Time) error {
	if _, err := db.Exec(ctx, `DELETE FROM login_challenges WHERE expires_at < now()`); err != nil {
		return err
	}
	_, err := db.Exec(ctx, `
		INSERT INTO login_challenges (token_hash, user_id, space_id, expires_at) VALUES ($1, $2, $3, $4)`,
		tokenHash, userID, space, expires)
	return err
}

// ChallengeUser returns the member a live sign-in waits a code from, or nil.
func ChallengeUser(ctx context.Context, db DB, space int64, tokenHash string) (*User, error) {
	var id int64
	err := db.QueryRow(ctx, `
		SELECT user_id FROM login_challenges WHERE token_hash = $1 AND space_id = $2 AND expires_at > now()`,
		tokenHash, space).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return MemberByID(ctx, db, space, id)
}

func DeleteChallenge(ctx context.Context, db DB, tokenHash string) error {
	_, err := db.Exec(ctx, `DELETE FROM login_challenges WHERE token_hash = $1`, tokenHash)
	return err
}

// Require2FA reports whether members of the space must sign in with two factors.
func Require2FA(ctx context.Context, db DB, space int64) (bool, error) {
	var on bool
	err := db.QueryRow(ctx, `SELECT require_2fa_from IS NOT NULL FROM spaces WHERE id = $1`, space).Scan(&on)
	return on, err
}

// SetRequire2FA keeps the time the requirement was first turned on.
func SetRequire2FA(ctx context.Context, db DB, space int64, on bool) error {
	_, err := db.Exec(ctx, `UPDATE spaces SET require_2fa_from = CASE WHEN $2 THEN coalesce(require_2fa_from, now()) END WHERE id = $1`, space, on)
	return err
}
