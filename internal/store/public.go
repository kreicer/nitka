package store

import "context"

// PublicRead reports whether anyone may read the space without signing in.
func PublicRead(ctx context.Context, db DB, space int64) (bool, error) {
	var on bool
	err := db.QueryRow(ctx, `SELECT public_read FROM spaces WHERE id = $1`, space).Scan(&on)
	return on, err
}

func SetPublicRead(ctx context.Context, db DB, space int64, on bool) error {
	_, err := db.Exec(ctx, `UPDATE spaces SET public_read = $2 WHERE id = $1`, space, on)
	return err
}

// FileOnPage reports whether a published page links to the file.
func FileOnPage(ctx context.Context, db DB, space int64, id string) (bool, error) {
	var on bool
	err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM file_refs WHERE space_id = $1 AND file_id::text = $2)`, space, id).Scan(&on)
	return on, err
}
