package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	StorageBuiltin  = "builtin"
	StorageExternal = "external"
)

// Storage is where the attachments of a space live. Secret is sealed.
type Storage struct {
	Active    string
	URL       string
	Region    string
	Bucket    string
	AccessKey string
	Secret    []byte
	MovingTo  *string
	Moved     int
	ToMove    int
	MoveError string
	MovedAt   *time.Time
}

// GetStorage returns the storage settings of a space; a space that never set
// them uses the built-in storage.
func GetStorage(ctx context.Context, db DB, space int64) (*Storage, error) {
	var s Storage
	err := db.QueryRow(ctx, `
		SELECT active, url, region, bucket, access_key, secret_key, moving_to, moved, to_move, move_error, moved_at
		FROM file_storage WHERE space_id = $1`, space).Scan(
		&s.Active, &s.URL, &s.Region, &s.Bucket, &s.AccessKey, &s.Secret, &s.MovingTo, &s.Moved, &s.ToMove, &s.MoveError, &s.MovedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return &Storage{Active: StorageBuiltin}, nil
	}
	return &s, err
}

// SetExternalStorage saves the external S3. A nil secret keeps the saved one.
func SetExternalStorage(ctx context.Context, db DB, space int64, url, region, bucket, accessKey string, secret []byte) error {
	_, err := db.Exec(ctx, `
		INSERT INTO file_storage (space_id, url, region, bucket, access_key, secret_key) VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (space_id) DO UPDATE SET url = EXCLUDED.url, region = EXCLUDED.region, bucket = EXCLUDED.bucket,
			access_key = EXCLUDED.access_key, secret_key = COALESCE(EXCLUDED.secret_key, file_storage.secret_key)`,
		space, url, region, bucket, accessKey, secret)
	return err
}

// ForgetExternalStorage removes the external S3 settings; only while the
// built-in storage is in use and nothing moves.
func ForgetExternalStorage(ctx context.Context, db DB, space int64) (bool, error) {
	tag, err := db.Exec(ctx, `
		UPDATE file_storage SET url = '', region = '', bucket = '', access_key = '', secret_key = NULL
		WHERE space_id = $1 AND active = 'builtin' AND moving_to IS NULL`, space)
	return tag.RowsAffected() > 0, err
}

// StartMove marks that files are being copied to the storage to. It fails
// when a different move is under way.
func StartMove(ctx context.Context, db DB, space int64, to string, total int) (bool, error) {
	tag, err := db.Exec(ctx, `
		INSERT INTO file_storage (space_id, moving_to, to_move) VALUES ($1, $2, $3)
		ON CONFLICT (space_id) DO UPDATE SET moving_to = EXCLUDED.moving_to, moved = 0, to_move = EXCLUDED.to_move, move_error = ''
		WHERE file_storage.active <> EXCLUDED.moving_to
			AND (file_storage.moving_to IS NULL OR file_storage.moving_to = EXCLUDED.moving_to)`,
		space, to, total)
	return tag.RowsAffected() > 0, err
}

func MoveProgress(ctx context.Context, db DB, space int64, moved, total int) error {
	_, err := db.Exec(ctx, `UPDATE file_storage SET moved = $2, to_move = $3 WHERE space_id = $1`, space, moved, total)
	return err
}

func MoveFailed(ctx context.Context, db DB, space int64, msg string) error {
	_, err := db.Exec(ctx, `UPDATE file_storage SET move_error = $2 WHERE space_id = $1`, space, msg)
	return err
}

// MoveDone makes the target of the move the active storage.
func MoveDone(ctx context.Context, db DB, space int64) error {
	_, err := db.Exec(ctx, `
		UPDATE file_storage SET active = moving_to, moving_to = NULL, move_error = '', moved_at = now()
		WHERE space_id = $1 AND moving_to IS NOT NULL`, space)
	return err
}

type FileBlob struct {
	ID   string
	Mime string
	Size int64
}

// FileBlobs lists every file of a space, oldest first.
func FileBlobs(ctx context.Context, db DB, space int64) ([]FileBlob, error) {
	rows, err := db.Query(ctx, `SELECT id::text, mime, size FROM files WHERE space_id = $1 ORDER BY created_at, id`, space)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (FileBlob, error) {
		var f FileBlob
		err := r.Scan(&f.ID, &f.Mime, &f.Size)
		return f, err
	})
}
