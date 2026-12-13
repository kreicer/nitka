package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type APIKey struct {
	ID       int64      `json:"id"`
	Name     string     `json:"name"`
	CanWrite bool       `json:"can_write"`
	Created  time.Time  `json:"created"`
	LastUsed *time.Time `json:"last_used"`
}

func CreateKey(ctx context.Context, db DB, space, userID int64, name, tokenHash string, canWrite bool) (*APIKey, error) {
	k := &APIKey{Name: name, CanWrite: canWrite}
	err := db.QueryRow(ctx, `
		INSERT INTO api_keys (space_id, user_id, name, token_hash, can_write) VALUES ($1, $2, $3, $4, $5)
		RETURNING id, created_at`, space, userID, name, tokenHash, canWrite).Scan(&k.ID, &k.Created)
	return k, err
}

func ListKeys(ctx context.Context, db DB, space, userID int64) ([]APIKey, error) {
	rows, err := db.Query(ctx, `
		SELECT id, name, can_write, created_at, last_used_at FROM api_keys
		WHERE space_id = $1 AND user_id = $2 ORDER BY created_at`, space, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (APIKey, error) {
		var k APIKey
		err := r.Scan(&k.ID, &k.Name, &k.CanWrite, &k.Created, &k.LastUsed)
		return k, err
	})
}

// DeleteKey revokes a key of the user; it reports whether there was one.
// DeleteKey deletes a key of the user and returns its name, or "" if there was none.
func DeleteKey(ctx context.Context, db DB, space, userID, id int64) (string, error) {
	var name string
	err := db.QueryRow(ctx, `DELETE FROM api_keys WHERE space_id = $1 AND user_id = $2 AND id = $3 RETURNING name`, space, userID, id).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return name, err
}

// RenameKey renames a key of the user; it reports whether there was one.
func RenameKey(ctx context.Context, db DB, space, userID, id int64, name string) (bool, error) {
	tag, err := db.Exec(ctx, `UPDATE api_keys SET name = $4 WHERE space_id = $1 AND user_id = $2 AND id = $3`, space, userID, id, name)
	return tag.RowsAffected() > 0, err
}

// RotateKey gives a key of the user a new token; the old one stops working.
// It returns nil if the user has no such key.
func RotateKey(ctx context.Context, db DB, space, userID, id int64, tokenHash string) (*APIKey, error) {
	var k APIKey
	err := db.QueryRow(ctx, `
		UPDATE api_keys SET token_hash = $4, last_used_at = NULL
		WHERE space_id = $1 AND user_id = $2 AND id = $3
		RETURNING id, name, can_write, created_at, last_used_at`, space, userID, id, tokenHash).
		Scan(&k.ID, &k.Name, &k.CanWrite, &k.Created, &k.LastUsed)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &k, err
}

// KeyUser returns the key and the member behind it and notes that the key was
// used, or nil.
func KeyUser(ctx context.Context, db DB, tokenHash string) (*User, *APIKey, int64, error) {
	var u User
	var k APIKey
	var space int64
	err := db.QueryRow(ctx, `
		UPDATE api_keys k SET last_used_at = now()
		FROM users u, memberships m
		WHERE k.token_hash = $1 AND u.id = k.user_id AND m.user_id = u.id AND m.space_id = k.space_id
		RETURNING u.id, u.login, m.role, k.space_id, k.id, k.name, k.can_write`, tokenHash).
		Scan(&u.ID, &u.Login, &u.Role, &space, &k.ID, &k.Name, &k.CanWrite)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, 0, nil
	}
	return &u, &k, space, err
}
