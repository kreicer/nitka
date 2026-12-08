package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nitka/internal/files"
	"nitka/internal/gitrepo"
	"nitka/internal/store"
)

// Target is the server a backup is restored into.
type Target struct {
	DatabaseURL string
	RepoDir     string
	Files       files.Blobs
	SecretFile  string
	// Force replaces a wiki that already has users.
	Force bool
	Log   *slog.Logger
}

var (
	ErrNotEmpty = errors.New("this server already has a wiki with users; restoring replaces it completely, add -force to do that")
	tableRe     = regexp.MustCompile(`^db/\d+-([a-z_0-9]+)\.copy$`)
	fileRe      = regexp.MustCompile(`^files/(\d+/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})$`)
)

// Restore replaces the database, the repository and the key file with those
// in the archive and puts its files into the built-in storage. The server
// must be stopped.
func Restore(ctx context.Context, archive string, t Target) error {
	if err := verify(archive); err != nil {
		return err
	}
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return errors.New("this is not a Nitka backup")
	}
	tr := tar.NewReader(gz)

	h, err := tr.Next()
	if err != nil || h.Name != "manifest.json" {
		return errors.New("this is not a Nitka backup")
	}
	var m Manifest
	if err := json.NewDecoder(tr).Decode(&m); err != nil || m.Format == 0 {
		return errors.New("this is not a Nitka backup")
	}
	if m.Format > format || m.Schema > store.Version {
		return errors.New("the backup was made by a newer version of Nitka: update this one first")
	}

	if err := wipe(ctx, t); err != nil {
		return err
	}
	st, err := store.OpenAt(ctx, t.DatabaseURL, m.Schema)
	if err != nil {
		return err
	}
	defer st.Close()
	conn, err := st.Pool().Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tables, err := tablesInOrder(ctx, tx)
	if err != nil {
		return err
	}
	if len(tables) > 0 {
		quoted := make([]string, len(tables))
		for i, name := range tables {
			quoted[i] = pgx.Identifier{name}.Sanitize()
		}
		if _, err := tx.Exec(ctx, "TRUNCATE "+strings.Join(quoted, ", ")+" CASCADE"); err != nil {
			return err
		}
	}

	var repo *gitrepo.Repo
	restored := 0
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("the backup is damaged: %w", err)
		}
		switch name := h.Name; {
		case name == "secret.key":
			if err := writeKey(t.SecretFile, tr); err != nil {
				return err
			}
		case tableRe.MatchString(name):
			table := tableRe.FindStringSubmatch(name)[1]
			if _, err := tx.Conn().PgConn().CopyFrom(ctx, tr, "COPY "+pgx.Identifier{table}.Sanitize()+" FROM STDIN"); err != nil {
				return fmt.Errorf("table %s: %w", table, err)
			}
		case name == "git/main.bundle":
			if repo, err = restoreGit(ctx, t.RepoDir, tr); err != nil {
				return fmt.Errorf("git: %w", err)
			}
		case fileRe.MatchString(name):
			if t.Files == nil {
				return errors.New("there is no file storage to put the files into")
			}
			if err := t.Files.Put(ctx, fileRe.FindStringSubmatch(name)[1], tr, h.Size, "application/octet-stream"); err != nil {
				return fmt.Errorf("file %s: %w", name, err)
			}
			restored++
		}
	}
	if err := resetSequences(ctx, tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	if repo == nil {
		if _, err := gitrepo.Init(ctx, t.RepoDir); err != nil {
			return err
		}
	}
	conn.Release()
	st.Close()
	// The rest of the migrations of this build.
	final, err := store.Open(ctx, t.DatabaseURL)
	if err != nil {
		return err
	}
	final.Close()
	if t.Log != nil {
		t.Log.Info("restored", "backup", filepath.Base(archive), "made", m.Created, "files", restored)
	}
	return nil
}

// verify reads the whole archive, so a damaged one is found before anything
// is wiped.
func verify(archive string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return errors.New("this is not a Nitka backup")
	}
	tr := tar.NewReader(gz)
	for {
		_, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err == nil {
			_, err = io.Copy(io.Discard, tr)
		}
		if err != nil {
			return fmt.Errorf("the backup is damaged: %w", err)
		}
	}
}

// wipe empties the database and the repository, refusing to destroy a wiki
// with users unless forced. A new server has none: setting it up creates a
// space and a system commit, but no one has signed up yet.
func wipe(ctx context.Context, t Target) error {
	pool, err := pgxpool.New(ctx, t.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	var users bool
	err = pool.QueryRow(ctx, `SELECT to_regclass('public.users') IS NOT NULL`).Scan(&users)
	if err == nil && users {
		err = pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users)`).Scan(&users)
	}
	if err != nil {
		return err
	}
	if users && !t.Force {
		return ErrNotEmpty
	}
	if _, err := pool.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		return err
	}
	return os.RemoveAll(t.RepoDir)
}

func writeKey(path string, r io.Reader) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".secret-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := io.Copy(tmp, r); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func restoreGit(ctx context.Context, dir string, r io.Reader) (*gitrepo.Repo, error) {
	tmp, err := os.CreateTemp("", "nitka-bundle-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, r); err != nil {
		tmp.Close()
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}
	repo, err := gitrepo.Init(ctx, dir)
	if err != nil {
		return nil, err
	}
	return repo, repo.FetchBundle(ctx, tmp.Name())
}

// resetSequences moves every serial past the ids loaded.
func resetSequences(ctx context.Context, tx pgx.Tx) error {
	rows, err := tx.Query(ctx, `
		SELECT table_name::text, column_name::text FROM information_schema.columns
		WHERE table_schema = 'public' AND column_default LIKE 'nextval(%'`)
	if err != nil {
		return err
	}
	type col struct{ table, column string }
	var cols []col
	err = forEach(rows, func(r pgx.Rows) error {
		var c col
		if err := r.Scan(&c.table, &c.column); err != nil {
			return err
		}
		cols = append(cols, c)
		return nil
	})
	if err != nil {
		return err
	}
	for _, c := range cols {
		t, k := pgx.Identifier{c.table}.Sanitize(), pgx.Identifier{c.column}.Sanitize()
		_, err := tx.Exec(ctx, fmt.Sprintf(
			`SELECT setval(pg_get_serial_sequence($1, $2), COALESCE((SELECT max(%s) FROM %s), 0) + 1, false)`, k, t),
			c.table, c.column)
		if err != nil {
			return err
		}
	}
	return nil
}
