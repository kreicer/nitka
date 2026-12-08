package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// DefaultFileTTLDays is the waiting time offered when automatic deletion is
// switched on. It is off by default.
const DefaultFileTTLDays = 30

type FilePage struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type File struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Mime        string     `json:"mime"`
	Size        int64      `json:"size"`
	SHA256      string     `json:"-"`
	By          string     `json:"uploaded_by"`
	Created     time.Time  `json:"created"`
	UnusedSince *time.Time `json:"unused_since"`
	Pages       []FilePage `json:"pages"`
}

var ErrFileExists = errors.New("file with this content exists")

// AddFile records an uploaded file; it counts as unused until a page links to it.
func AddFile(ctx context.Context, db DB, space int64, f *File, by int64) error {
	_, err := db.Exec(ctx, `
		INSERT INTO files (id, space_id, sha256, name, mime, size, uploaded_by) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		f.ID, space, f.SHA256, f.Name, f.Mime, f.Size, by)
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		return ErrFileExists
	}
	return err
}

// FileBySHA finds a file with the same content. An unused one starts its
// waiting time again, since it is about to be linked.
func FileBySHA(ctx context.Context, db DB, space int64, sha string) (*File, error) {
	if _, err := db.Exec(ctx, `
		UPDATE files SET unused_since = now() WHERE space_id = $1 AND sha256 = $2 AND unused_since IS NOT NULL`, space, sha); err != nil {
		return nil, err
	}
	fs, err := queryFiles(ctx, db, `WHERE f.space_id = $1 AND f.sha256 = $2`, space, sha)
	if err != nil || len(fs) == 0 {
		return nil, err
	}
	return fs[0], nil
}

func FileByID(ctx context.Context, db DB, space int64, id string) (*File, error) {
	fs, err := queryFiles(ctx, db, `WHERE f.space_id = $1 AND f.id::text = $2`, space, id)
	if err != nil || len(fs) == 0 {
		return nil, err
	}
	return fs[0], nil
}

// ListFiles returns the files with the given ids, or all files if ids is nil.
func ListFiles(ctx context.Context, db DB, space int64, ids []string) ([]*File, error) {
	if ids == nil {
		return queryFiles(ctx, db, `WHERE f.space_id = $1 ORDER BY f.created_at DESC`, space)
	}
	return queryFiles(ctx, db, `WHERE f.space_id = $1 AND f.id::text = ANY($2) ORDER BY f.created_at`, space, ids)
}

func queryFiles(ctx context.Context, db DB, where string, args ...any) ([]*File, error) {
	rows, err := db.Query(ctx, `
		SELECT f.id::text, f.name, f.mime, f.size, f.sha256, coalesce(u.login, ''), f.created_at, f.unused_since,
			coalesce((SELECT json_agg(json_build_object('id', p.id, 'title', p.title) ORDER BY p.title)
				FROM file_refs r JOIN pages p ON p.space_id = r.space_id AND p.id = r.page_id
				WHERE r.space_id = f.space_id AND r.file_id = f.id), '[]')
		FROM files f LEFT JOIN users u ON u.id = f.uploaded_by `+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*File, error) {
		var f File
		err := r.Scan(&f.ID, &f.Name, &f.Mime, &f.Size, &f.SHA256, &f.By, &f.Created, &f.UnusedSince, &f.Pages)
		return &f, err
	})
}

func RenameFile(ctx context.Context, db DB, space int64, id, name string) error {
	_, err := db.Exec(ctx, `UPDATE files SET name = $3 WHERE space_id = $1 AND id::text = $2`, space, id, name)
	return err
}

func DeleteFile(ctx context.Context, db DB, space int64, id string) error {
	_, err := db.Exec(ctx, `DELETE FROM files WHERE space_id = $1 AND id::text = $2`, space, id)
	return err
}

// SetFileRefs replaces the files a page links to.
func SetFileRefs(ctx context.Context, db DB, space int64, pageID string, ids []string) error {
	if _, err := db.Exec(ctx, `DELETE FROM file_refs WHERE space_id = $1 AND page_id = $2`, space, pageID); err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	_, err := db.Exec(ctx, `
		INSERT INTO file_refs (space_id, page_id, file_id)
		SELECT $1, $2, unnest($3::uuid[]) ON CONFLICT DO NOTHING`, space, pageID, ids)
	return err
}

// MarkUnusedFiles updates which files are used now: by a page, a draft or a
// conflict.
func MarkUnusedFiles(ctx context.Context, db DB, space int64) error {
	const used = `(EXISTS (SELECT 1 FROM file_refs r WHERE r.space_id = f.space_id AND r.file_id = f.id)
		OR EXISTS (SELECT 1 FROM drafts d WHERE d.space_id = f.space_id AND strpos(d.content::text, f.id::text) > 0)
		OR EXISTS (SELECT 1 FROM conflicts c WHERE c.space_id = f.space_id AND strpos(c.ours::text, f.id::text) > 0))`
	if _, err := db.Exec(ctx, `UPDATE files f SET unused_since = NULL WHERE space_id = $1 AND unused_since IS NOT NULL AND `+used, space); err != nil {
		return err
	}
	_, err := db.Exec(ctx, `UPDATE files f SET unused_since = now() WHERE space_id = $1 AND unused_since IS NULL AND NOT `+used, space)
	return err
}

// FileTTLDays returns the days an unused file is kept, or nil when automatic
// deletion is off.
func FileTTLDays(ctx context.Context, db DB, space int64) (*int, error) {
	var days *int
	err := db.QueryRow(ctx, `SELECT file_ttl_days FROM spaces WHERE id = $1`, space).Scan(&days)
	return days, err
}

// SetFileTTLDays turns automatic deletion on for days, or off for nil.
func SetFileTTLDays(ctx context.Context, db DB, space int64, days *int) error {
	_, err := db.Exec(ctx, `UPDATE spaces SET file_ttl_days = $2 WHERE id = $1`, space, days)
	return err
}

// ExpiredFiles returns the ids of files unused for longer than the given days.
// It returns nothing when automatic deletion is off.
func ExpiredFiles(ctx context.Context, db DB, space int64) ([]string, error) {
	days, err := FileTTLDays(ctx, db, space)
	if err != nil || days == nil {
		return nil, err
	}
	if err := MarkUnusedFiles(ctx, db, space); err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT id::text FROM files WHERE space_id = $1 AND unused_since < $2`, space,
		time.Now().Add(-time.Duration(*days)*24*time.Hour))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// DeleteOrphan removes file id if nothing uses it at the moment of the
// deletion, and reports whether it did.
func DeleteOrphan(ctx context.Context, db DB, space int64, id string) (bool, error) {
	const used = `EXISTS (SELECT 1 FROM file_refs r WHERE r.space_id = f.space_id AND r.file_id = f.id)
		OR EXISTS (SELECT 1 FROM drafts d WHERE d.space_id = f.space_id AND strpos(d.content::text, f.id::text) > 0)
		OR EXISTS (SELECT 1 FROM conflicts c WHERE c.space_id = f.space_id AND strpos(c.ours::text, f.id::text) > 0)`
	tag, err := db.Exec(ctx, `DELETE FROM files f WHERE f.space_id = $1 AND f.id::text = $2 AND NOT (`+used+`)`, space, id)
	return tag.RowsAffected() == 1, err
}

// OrphanFiles returns the ids of files no page, draft or conflict uses.
func OrphanFiles(ctx context.Context, db DB, space int64) ([]string, error) {
	if err := MarkUnusedFiles(ctx, db, space); err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT id::text FROM files WHERE space_id = $1 AND unused_since IS NOT NULL`, space)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
