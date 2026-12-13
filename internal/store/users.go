package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	RoleReader = "reader"
	RoleEditor = "editor"
	RoleAdmin  = "admin"
)

var (
	ErrLoginTaken = errors.New("store: login is taken")
	ErrSpaceTaken = errors.New("store: space already has members")
)

type User struct {
	ID           int64
	Login        string
	PasswordHash string
	Role         string
	TwoFactor    bool
}

// RegisterFirstAdmin creates the first user of a space as its admin. It fails
// with ErrSpaceTaken once the space has any member.
func RegisterFirstAdmin(ctx context.Context, db DB, space int64, login, passwordHash string) (*User, error) {
	if _, err := db.Exec(ctx, `SELECT 1 FROM spaces WHERE id = $1 FOR UPDATE`, space); err != nil {
		return nil, err
	}
	var n int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM memberships WHERE space_id = $1`, space).Scan(&n); err != nil {
		return nil, err
	}
	if n > 0 {
		return nil, ErrSpaceTaken
	}
	return CreateMember(ctx, db, space, login, passwordHash, RoleAdmin)
}

// CreateMember creates a user with a role in the space.
func CreateMember(ctx context.Context, db DB, space int64, login, passwordHash, role string) (*User, error) {
	u := &User{Login: login, PasswordHash: passwordHash, Role: role}
	err := db.QueryRow(ctx, `INSERT INTO users (login, password_hash) VALUES ($1, $2) RETURNING id`, login, passwordHash).Scan(&u.ID)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return nil, ErrLoginTaken
	}
	if err != nil {
		return nil, err
	}
	_, err = db.Exec(ctx, `INSERT INTO memberships (space_id, user_id, role) VALUES ($1, $2, $3)`, space, u.ID, role)
	return u, err
}

func HasMembers(ctx context.Context, db DB, space int64) (bool, error) {
	var ok bool
	err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM memberships WHERE space_id = $1)`, space).Scan(&ok)
	return ok, err
}

// MemberByLogin returns the user with their role in the space, or nil.
func MemberByLogin(ctx context.Context, db DB, space int64, login string) (*User, error) {
	var u User
	err := db.QueryRow(ctx, `
		SELECT u.id, u.login, u.password_hash, m.role, u.totp_secret IS NOT NULL FROM users u
		JOIN memberships m ON m.user_id = u.id AND m.space_id = $1
		WHERE u.login = $2`, space, login).Scan(&u.ID, &u.Login, &u.PasswordHash, &u.Role, &u.TwoFactor)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &u, err
}

func CreateSession(ctx context.Context, db DB, tokenHash string, userID, space int64, expires time.Time) error {
	_, err := db.Exec(ctx, `
		INSERT INTO sessions (token_hash, user_id, space_id, expires_at) VALUES ($1, $2, $3, $4)`,
		tokenHash, userID, space, expires)
	return err
}

// SessionUser returns the member behind a live session, or nil.
func SessionUser(ctx context.Context, db DB, tokenHash string) (*User, int64, error) {
	var u User
	var space int64
	err := db.QueryRow(ctx, `
		SELECT u.id, u.login, m.role, u.totp_secret IS NOT NULL, s.space_id FROM sessions s
		JOIN users u ON u.id = s.user_id
		JOIN memberships m ON m.user_id = u.id AND m.space_id = s.space_id
		WHERE s.token_hash = $1 AND s.expires_at > now()`, tokenHash).Scan(&u.ID, &u.Login, &u.Role, &u.TwoFactor, &space)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, nil
	}
	return &u, space, err
}

func DeleteSession(ctx context.Context, db DB, tokenHash string) error {
	_, err := db.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, tokenHash)
	return err
}
