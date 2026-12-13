// Package store keeps the PostgreSQL index of a space. Everything in pages,
// dependencies and hash_at_commit is derived from git and can be rebuilt.
package store

import (
	"context"
	_ "embed"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"nitka/internal/page"
)

//go:embed schema.sql
var schemaV1 string

//go:embed schema2.sql
var schemaV2 string

//go:embed schema3.sql
var schemaV3 string

//go:embed schema4.sql
var schemaV4 string

//go:embed schema5.sql
var schemaV5 string

//go:embed schema6.sql
var schemaV6 string

//go:embed schema7.sql
var schemaV7 string

//go:embed schema8.sql
var schemaV8 string

//go:embed schema9.sql
var schemaV9 string

//go:embed schema10.sql
var schemaV10 string

//go:embed schema11.sql
var schemaV11 string

//go:embed schema12.sql
var schemaV12 string

//go:embed schema13.sql
var schemaV13 string

//go:embed schema14.sql
var schemaV14 string

//go:embed schema15.sql
var schemaV15 string

//go:embed schema16.sql
var schemaV16 string

//go:embed schema17.sql
var schemaV17 string

//go:embed schema18.sql
var schemaV18 string

//go:embed schema19.sql
var schemaV19 string

//go:embed schema20.sql
var schemaV20 string

//go:embed schema21.sql
var schemaV21 string

var migrations = []string{schemaV1, schemaV2, schemaV3, schemaV4, schemaV5, schemaV6, schemaV7, schemaV8, schemaV9, schemaV10, schemaV11, schemaV12, schemaV13, schemaV14, schemaV15, schemaV16, schemaV17, schemaV18, schemaV19, schemaV20, schemaV21}

type Store struct {
	pool *pgxpool.Pool
}

type Space struct {
	ID            int64
	Slug          string
	RepoPath      string
	LastProcessed string
}

// Page is the indexed form of a page file at the last processed commit.
type Page struct {
	ID          string
	Path        string
	Title       string
	Icon        string
	Author      string
	Domain      string
	Freshness   string
	Summary     string
	Answers     []string
	ContentHash string
	IsStub      bool
	BodyText    string
	DependsOn   []page.Dependency
}

// DB is satisfied by both the pool and a transaction.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Version is the schema version this build migrates to.
var Version = len(migrations)

func Open(ctx context.Context, url string) (*Store, error) {
	return OpenAt(ctx, url, Version)
}

// OpenAt migrates the schema only up to version: a restore loads data made
// by an older build into its own schema, then migrates the rest.
func OpenAt(ctx context.Context, url string, version int) (*Store, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	s := &Store{pool: pool}
	if err := s.migrate(ctx, version); err != nil {
		pool.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() { s.pool.Close() }

func (s *Store) DB() DB { return s.pool }

// Pool is for work the DB interface does not cover, such as COPY.
func (s *Store) Pool() *pgxpool.Pool { return s.pool }

func (s *Store) migrate(ctx context.Context, upTo int) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7316)`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_version (version int NOT NULL)`); err != nil {
			return err
		}
		var v int
		err := tx.QueryRow(ctx, `SELECT version FROM schema_version`).Scan(&v)
		if errors.Is(err, pgx.ErrNoRows) {
			if _, err := tx.Exec(ctx, `INSERT INTO schema_version VALUES (0)`); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		for ; v < upTo; v++ {
			if _, err := tx.Exec(ctx, migrations[v]); err != nil {
				return fmt.Errorf("migration %d: %w", v+1, err)
			}
		}
		_, err = tx.Exec(ctx, `UPDATE schema_version SET version = $1`, v)
		return err
	})
}

// Tx runs fn in a transaction.
func (s *Store) Tx(ctx context.Context, fn func(DB) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return fn(tx) })
}

func (s *Store) EnsureSpace(ctx context.Context, slug, repoPath string) (*Space, error) {
	sp := &Space{Slug: slug}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO spaces (slug, repo_path) VALUES ($1, $2)
		ON CONFLICT (slug) DO UPDATE SET slug = EXCLUDED.slug
		RETURNING id, repo_path, last_processed`, slug, repoPath).Scan(&sp.ID, &sp.RepoPath, &sp.LastProcessed)
	return sp, err
}

// LastProcessed locks the space row until the transaction ends, so only one
// processor works on a space at a time.
func LastProcessed(ctx context.Context, db DB, space int64) (string, error) {
	var c string
	err := db.QueryRow(ctx, `SELECT last_processed FROM spaces WHERE id = $1 FOR UPDATE`, space).Scan(&c)
	return c, err
}

// Processed reads the last processed commit without locking.
func Processed(ctx context.Context, db DB, space int64) (string, error) {
	var c string
	err := db.QueryRow(ctx, `SELECT last_processed FROM spaces WHERE id = $1`, space).Scan(&c)
	return c, err
}

func SetLastProcessed(ctx context.Context, db DB, space int64, commit string) error {
	_, err := db.Exec(ctx, `UPDATE spaces SET last_processed = $2 WHERE id = $1`, space, commit)
	return err
}

func ClearIndex(ctx context.Context, db DB, space int64) error {
	_, err := db.Exec(ctx, `DELETE FROM pages WHERE space_id = $1`, space)
	return err
}

func UpsertPage(ctx context.Context, db DB, space int64, p *Page) error {
	answers := p.Answers
	if answers == nil {
		answers = []string{}
	}
	_, err := db.Exec(ctx, `
		INSERT INTO pages (space_id, id, path, title, author, domain, freshness, summary, answers, content_hash, is_stub, body_text, icon, search)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13,
			setweight(to_tsvector('simple', $4), 'A') ||
			setweight(to_tsvector('simple', $8 || ' ' || array_to_string($9::text[], ' ')), 'B') ||
			setweight(to_tsvector('simple', $12), 'C'))
		ON CONFLICT (space_id, id) DO UPDATE SET
			path = EXCLUDED.path, title = EXCLUDED.title, author = EXCLUDED.author,
			domain = EXCLUDED.domain, freshness = EXCLUDED.freshness, summary = EXCLUDED.summary,
			answers = EXCLUDED.answers, content_hash = EXCLUDED.content_hash, is_stub = EXCLUDED.is_stub,
			body_text = EXCLUDED.body_text, icon = EXCLUDED.icon, search = EXCLUDED.search`,
		space, p.ID, p.Path, p.Title, p.Author, p.Domain, p.Freshness, p.Summary, answers, p.ContentHash, p.IsStub, p.BodyText, p.Icon)
	if err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `DELETE FROM dependencies WHERE space_id = $1 AND page_id = $2`, space, p.ID); err != nil {
		return err
	}
	for _, d := range p.DependsOn {
		if _, err := db.Exec(ctx, `
			INSERT INTO dependencies (space_id, page_id, dep_id, reviewed, state) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT DO NOTHING`, space, p.ID, d.ID, d.Reviewed, d.State); err != nil {
			return err
		}
	}
	return nil
}

func DeletePage(ctx context.Context, db DB, space int64, id string) error {
	_, err := db.Exec(ctx, `DELETE FROM pages WHERE space_id = $1 AND id = $2`, space, id)
	return err
}

// GetPage returns nil if the page is not indexed.
func GetPage(ctx context.Context, db DB, space int64, id string) (*Page, error) {
	ps, err := queryPages(ctx, db, `WHERE space_id = $1 AND id = $2`, space, id)
	if err != nil || len(ps) == 0 {
		return nil, err
	}
	return ps[0], nil
}

func PageByPath(ctx context.Context, db DB, space int64, path string) (*Page, error) {
	ps, err := queryPages(ctx, db, `WHERE space_id = $1 AND path = $2`, space, path)
	if err != nil || len(ps) == 0 {
		return nil, err
	}
	return ps[0], nil
}

func ListPages(ctx context.Context, db DB, space int64, onlyOutdated bool) ([]*Page, error) {
	if onlyOutdated {
		return queryPages(ctx, db, `WHERE space_id = $1 AND freshness = $2 ORDER BY path`, space, page.PossiblyOutdated)
	}
	return queryPages(ctx, db, `WHERE space_id = $1 ORDER BY path`, space)
}

// Links returns the dependency ids of every page in the space.
func Links(ctx context.Context, db DB, space int64) (map[string][]string, error) {
	rows, err := db.Query(ctx, `SELECT page_id, dep_id FROM dependencies WHERE space_id = $1 ORDER BY page_id, dep_id`, space)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	res := map[string][]string{}
	for rows.Next() {
		var p, d string
		if err := rows.Scan(&p, &d); err != nil {
			return nil, err
		}
		res[p] = append(res[p], d)
	}
	return res, rows.Err()
}

// Dependents returns ids of pages that depend on any of ids.
func Dependents(ctx context.Context, db DB, space int64, ids []string) ([]string, error) {
	rows, err := db.Query(ctx, `
		SELECT DISTINCT page_id FROM dependencies WHERE space_id = $1 AND dep_id = ANY($2)`, space, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func queryPages(ctx context.Context, db DB, where string, args ...any) ([]*Page, error) {
	rows, err := db.Query(ctx, `
		SELECT id, path, title, author, domain, freshness, summary, answers, content_hash, is_stub, body_text, icon
		FROM pages `+where, args...)
	if err != nil {
		return nil, err
	}
	ps, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*Page, error) {
		var p Page
		err := r.Scan(&p.ID, &p.Path, &p.Title, &p.Author, &p.Domain, &p.Freshness, &p.Summary, &p.Answers, &p.ContentHash, &p.IsStub, &p.BodyText, &p.Icon)
		return &p, err
	})
	if err != nil {
		return nil, err
	}
	for _, p := range ps {
		drows, err := db.Query(ctx, `
			SELECT dep_id, reviewed, state FROM dependencies
			WHERE space_id = $1 AND page_id = $2 ORDER BY dep_id`, args[0], p.ID)
		if err != nil {
			return nil, err
		}
		p.DependsOn, err = pgx.CollectRows(drows, func(r pgx.CollectableRow) (page.Dependency, error) {
			var d page.Dependency
			err := r.Scan(&d.ID, &d.Reviewed, &d.State)
			return d, err
		})
		if err != nil {
			return nil, err
		}
	}
	return ps, nil
}

// HashAt returns the cached content hash of a page at a commit.
func HashAt(ctx context.Context, db DB, space int64, id, commit string) (hash string, ok bool, err error) {
	err = db.QueryRow(ctx, `
		SELECT hash FROM hash_at_commit WHERE space_id = $1 AND page_id = $2 AND commit_id = $3`,
		space, id, commit).Scan(&hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	return hash, err == nil, err
}

func PutHashAt(ctx context.Context, db DB, space int64, id, commit, hash string) error {
	_, err := db.Exec(ctx, `
		INSERT INTO hash_at_commit (space_id, page_id, commit_id, hash) VALUES ($1, $2, $3, $4)
		ON CONFLICT DO NOTHING`, space, id, commit, hash)
	return err
}
