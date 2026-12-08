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
	Created  time.Time  `json:"created"`
	LastUsed *time.Time `json:"last_used"`
}

func CreateKey(ctx context.Context, db DB, space, userID int64, name, tokenHash string) (*APIKey, error) {
	k := &APIKey{Name: name}
	err := db.QueryRow(ctx, `
		INSERT INTO api_keys (space_id, user_id, name, token_hash) VALUES ($1, $2, $3, $4)
		RETURNING id, created_at`, space, userID, name, tokenHash).Scan(&k.ID, &k.Created)
	return k, err
}

func ListKeys(ctx context.Context, db DB, space, userID int64) ([]APIKey, error) {
	rows, err := db.Query(ctx, `
		SELECT id, name, created_at, last_used_at FROM api_keys
		WHERE space_id = $1 AND user_id = $2 ORDER BY created_at`, space, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (APIKey, error) {
		var k APIKey
		err := r.Scan(&k.ID, &k.Name, &k.Created, &k.LastUsed)
		return k, err
	})
}

// DeleteKey revokes a key of the user; it reports whether there was one.
func DeleteKey(ctx context.Context, db DB, space, userID, id int64) (bool, error) {
	tag, err := db.Exec(ctx, `DELETE FROM api_keys WHERE space_id = $1 AND user_id = $2 AND id = $3`, space, userID, id)
	return tag.RowsAffected() > 0, err
}

// KeyUser returns the member behind a key and notes that the key was used, or nil.
func KeyUser(ctx context.Context, db DB, tokenHash string) (*User, int64, error) {
	var u User
	var space int64
	err := db.QueryRow(ctx, `
		UPDATE api_keys k SET last_used_at = now()
		FROM users u, memberships m
		WHERE k.token_hash = $1 AND u.id = k.user_id AND m.user_id = u.id AND m.space_id = k.space_id
		RETURNING u.id, u.login, m.role, k.space_id`, tokenHash).Scan(&u.ID, &u.Login, &u.Role, &space)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, nil
	}
	return &u, space, err
}
