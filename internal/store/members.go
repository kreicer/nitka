package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	LinkInvite = "invite"
	LinkReset  = "reset"
)

var ErrLastAdmin = errors.New("store: the space needs at least one admin")

func ValidRole(r string) bool { return r == RoleReader || r == RoleEditor || r == RoleAdmin }

type Member struct {
	ID     int64     `json:"id"`
	Login  string    `json:"login"`
	Role   string    `json:"role"`
	Joined time.Time `json:"joined"`
	Pages  int       `json:"pages"`
	// TwoFactor is on when the member signs in with a code from an app.
	TwoFactor bool `json:"two_factor"`
	Profile
}

// Profile is what a user tells about themselves: full name, what they do in
// the team and a few words more.
type Profile struct {
	Name  string `json:"name"`
	Job   string `json:"job"`
	About string `json:"about"`
}

// ListMembers returns the members of a space with the number of pages each
// one is the author of.
func ListMembers(ctx context.Context, db DB, space int64) ([]Member, error) {
	rows, err := db.Query(ctx, `
		SELECT u.id, u.login, m.role, u.created_at,
			(SELECT count(*) FROM pages p WHERE p.space_id = m.space_id AND p.author = u.login),
			u.totp_secret IS NOT NULL, u.name, u.job, u.about
		FROM memberships m JOIN users u ON u.id = m.user_id
		WHERE m.space_id = $1 ORDER BY u.login`, space)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Member, error) {
		var m Member
		err := r.Scan(&m.ID, &m.Login, &m.Role, &m.Joined, &m.Pages, &m.TwoFactor, &m.Name, &m.Job, &m.About)
		return m, err
	})
}

// MemberByID returns a member of the space, or nil.
func MemberByID(ctx context.Context, db DB, space, id int64) (*User, error) {
	var u User
	err := db.QueryRow(ctx, `
		SELECT u.id, u.login, m.role, u.totp_secret IS NOT NULL FROM users u
		JOIN memberships m ON m.user_id = u.id AND m.space_id = $1
		WHERE u.id = $2`, space, id).Scan(&u.ID, &u.Login, &u.Role, &u.TwoFactor)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &u, err
}

// lockAdmins serializes changes that could leave the space without an admin
// and returns how many admins it has.
func lockAdmins(ctx context.Context, db DB, space int64) (int, error) {
	if _, err := db.Exec(ctx, `SELECT 1 FROM spaces WHERE id = $1 FOR UPDATE`, space); err != nil {
		return 0, err
	}
	var n int
	err := db.QueryRow(ctx, `SELECT count(*) FROM memberships WHERE space_id = $1 AND role = 'admin'`, space).Scan(&n)
	return n, err
}

// SetRole changes the role of a member. Call it in a transaction.
func SetRole(ctx context.Context, db DB, space int64, u *User, role string) error {
	n, err := lockAdmins(ctx, db, space)
	if err != nil {
		return err
	}
	if u.Role == RoleAdmin && role != RoleAdmin && n <= 1 {
		return ErrLastAdmin
	}
	_, err = db.Exec(ctx, `UPDATE memberships SET role = $3 WHERE space_id = $1 AND user_id = $2`, space, u.ID, role)
	return err
}

// RemoveMember takes a user out of the space with their sessions, keys,
// conflicts and links there; shared drafts stay, without a last editor; a user left without spaces is deleted. Call it in a
// transaction.
func RemoveMember(ctx context.Context, db DB, space int64, u *User) error {
	n, err := lockAdmins(ctx, db, space)
	if err != nil {
		return err
	}
	if u.Role == RoleAdmin && n <= 1 {
		return ErrLastAdmin
	}
	for _, q := range []string{
		`DELETE FROM sessions WHERE space_id = $1 AND user_id = $2`,
		`DELETE FROM api_keys WHERE space_id = $1 AND user_id = $2`,
		`UPDATE drafts SET user_id = NULL WHERE space_id = $1 AND user_id = $2`,
		`DELETE FROM conflicts WHERE space_id = $1 AND user_id = $2`,
		`DELETE FROM links WHERE space_id = $1 AND user_id = $2`,
		`DELETE FROM memberships WHERE space_id = $1 AND user_id = $2`,
	} {
		if _, err := db.Exec(ctx, q, space, u.ID); err != nil {
			return err
		}
	}
	_, err = db.Exec(ctx, `DELETE FROM users WHERE id = $1 AND NOT EXISTS (SELECT 1 FROM memberships WHERE user_id = $1)`, u.ID)
	return err
}

// LoginFree reports whether no user has the login.
func LoginFree(ctx context.Context, db DB, login string) (bool, error) {
	var taken bool
	err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE login = $1)`, login).Scan(&taken)
	return !taken, err
}

func SetProfile(ctx context.Context, db DB, userID int64, p Profile) error {
	_, err := db.Exec(ctx, `UPDATE users SET name = $2, job = $3, about = $4 WHERE id = $1`, userID, p.Name, p.Job, p.About)
	return err
}

func RenameUser(ctx context.Context, db DB, userID int64, login string) error {
	_, err := db.Exec(ctx, `UPDATE users SET login = $2 WHERE id = $1`, userID, login)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrLoginTaken
	}
	return err
}

// PasswordHash returns the password hash of a user.
func PasswordHash(ctx context.Context, db DB, userID int64) (string, error) {
	var h string
	err := db.QueryRow(ctx, `SELECT password_hash FROM users WHERE id = $1`, userID).Scan(&h)
	return h, err
}

// SetPassword changes the password and ends every session of the user.
func SetPassword(ctx context.Context, db DB, userID int64, passwordHash string) error {
	if _, err := db.Exec(ctx, `UPDATE users SET password_hash = $2 WHERE id = $1`, userID, passwordHash); err != nil {
		return err
	}
	_, err := db.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, userID)
	return err
}

type Link struct {
	ID      int64     `json:"id"`
	Kind    string    `json:"kind"`
	Role    string    `json:"role,omitempty"`
	UserID  int64     `json:"-"`
	Login   string    `json:"login,omitempty"`
	Created time.Time `json:"created"`
	Expires time.Time `json:"expires"`
}

// CreateLink stores a one-time link. A new reset link replaces the previous
// one of the same user.
func CreateLink(ctx context.Context, db DB, space int64, kind, role string, userID, createdBy int64, tokenHash string, expires time.Time) error {
	if _, err := db.Exec(ctx, `DELETE FROM links WHERE expires_at < now()`); err != nil {
		return err
	}
	if kind == LinkReset {
		if _, err := db.Exec(ctx, `DELETE FROM links WHERE space_id = $1 AND kind = 'reset' AND user_id = $2`, space, userID); err != nil {
			return err
		}
	}
	_, err := db.Exec(ctx, `
		INSERT INTO links (token_hash, space_id, kind, role, user_id, created_by, expires_at)
		VALUES ($1, $2, $3, $4, NULLIF($5, 0), NULLIF($6, 0), $7)`,
		tokenHash, space, kind, role, userID, createdBy, expires)
	return err
}

const linkColumns = `l.id, l.kind, l.role, coalesce(l.user_id, 0), coalesce(u.login, ''), l.created_at, l.expires_at`

func scanLink(r pgx.Row) (Link, error) {
	var l Link
	err := r.Scan(&l.ID, &l.Kind, &l.Role, &l.UserID, &l.Login, &l.Created, &l.Expires)
	return l, err
}

// ListInvites returns the invites of the space that have not been used or expired.
func ListInvites(ctx context.Context, db DB, space int64) ([]Link, error) {
	rows, err := db.Query(ctx, `
		SELECT `+linkColumns+` FROM links l LEFT JOIN users u ON u.id = l.user_id
		WHERE l.space_id = $1 AND l.kind = 'invite' AND l.expires_at > now()
		ORDER BY l.created_at DESC`, space)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Link, error) { return scanLink(r) })
}

// DeleteInvite revokes an invite; it reports whether there was one.
func DeleteInvite(ctx context.Context, db DB, space, id int64) (bool, error) {
	tag, err := db.Exec(ctx, `DELETE FROM links WHERE space_id = $1 AND id = $2 AND kind = 'invite'`, space, id)
	return tag.RowsAffected() > 0, err
}

// PeekLink returns a live link without using it, or nil.
func PeekLink(ctx context.Context, db DB, space int64, tokenHash string) (*Link, error) {
	l, err := scanLink(db.QueryRow(ctx, `
		SELECT `+linkColumns+` FROM links l LEFT JOIN users u ON u.id = l.user_id
		WHERE l.space_id = $1 AND l.token_hash = $2 AND l.expires_at > now()`, space, tokenHash))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &l, err
}

// TakeLink uses up a live link of the kind and returns it, or nil. Call it in
// a transaction, so that a failed sign-up leaves the link usable.
func TakeLink(ctx context.Context, db DB, space int64, kind, tokenHash string) (*Link, error) {
	l, err := scanLink(db.QueryRow(ctx, `
		WITH l AS (
			DELETE FROM links WHERE space_id = $1 AND kind = $2 AND token_hash = $3 AND expires_at > now()
			RETURNING *
		)
		SELECT `+linkColumns+` FROM l LEFT JOIN users u ON u.id = l.user_id`, space, kind, tokenHash))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &l, err
}
