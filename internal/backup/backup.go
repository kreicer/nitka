// Package backup makes one archive of all a wiki server keeps: the database,
// the git repository, the files of the built-in storage and the key file. It
// also restores such an archive into an empty server.
//
// The archive is a .tar.gz with, in this order: manifest.json, secret.key,
// db/NN-<table>.copy (COPY text format, tables ordered so that a table comes
// after those it refers to), git/main.bundle and files/<space>/<id>.
package backup

import (
	"archive/tar"
	"bytes"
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
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"nitka/internal/files"
	"nitka/internal/gitrepo"
	"nitka/internal/store"
)

const format = 1

var (
	ErrRunning = errors.New("a backup is being made already")
	nameRe     = regexp.MustCompile(`^nitka-\d{8}-\d{6}\.tar\.gz$`)
)

type Manifest struct {
	Format  int       `json:"format"`
	Schema  int       `json:"schema"`
	Created time.Time `json:"created"`
}

// Backup makes archives in Dir. Files is the built-in storage; files of
// spaces that use an external S3 stay out, that storage keeps them itself.
type Backup struct {
	Store      *store.Store
	Repo       *gitrepo.Repo
	Files      files.Blobs
	SecretFile string
	Dir        string
	Log        *slog.Logger
	Now        func() time.Time

	mu      sync.Mutex
	running bool
}

type Archive struct {
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	Created time.Time `json:"created"`
}

func (b *Backup) now() time.Time {
	if b.Now == nil {
		return time.Now()
	}
	return b.Now()
}

func (b *Backup) Running() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.running
}

func (b *Backup) begin() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.running {
		return false
	}
	b.running = true
	return true
}

func (b *Backup) end() {
	b.mu.Lock()
	b.running = false
	b.mu.Unlock()
}

// Make creates an archive, records the result and deletes archives beyond
// the number to keep.
func (b *Backup) Make(ctx context.Context) error {
	if !b.begin() {
		return ErrRunning
	}
	defer b.end()
	return b.make(ctx)
}

// Start makes a backup in the background; false means one is under way.
func (b *Backup) Start(ctx context.Context) bool {
	if !b.begin() {
		return false
	}
	go func() {
		defer b.end()
		if err := b.make(ctx); err != nil && ctx.Err() == nil {
			b.Log.Error("backup", "err", err)
		}
	}()
	return true
}

func (b *Backup) make(ctx context.Context) error {
	a, err := b.create(ctx)
	db := b.Store.DB()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		store.BackupFailed(ctx, db, err.Error())
		return err
	}
	if err := store.BackupMade(ctx, db, a.Name, a.Size); err != nil {
		return err
	}
	st, err := store.GetBackupSettings(ctx, db)
	if err != nil {
		return err
	}
	return b.Prune(st.Keep)
}

// Create writes a new archive without recording it.
func (b *Backup) Create(ctx context.Context) (Archive, error) {
	if !b.begin() {
		return Archive{}, ErrRunning
	}
	defer b.end()
	return b.create(ctx)
}

func (b *Backup) create(ctx context.Context) (a Archive, err error) {
	if err := os.MkdirAll(b.Dir, 0o700); err != nil {
		return a, err
	}
	tmp, err := os.CreateTemp(b.Dir, ".nitka-*.tmp")
	if err != nil {
		return a, err
	}
	defer func() {
		if err != nil {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()
	gz := gzip.NewWriter(tmp)
	w := &writer{tw: tar.NewWriter(gz), at: b.now()}

	objs, err := b.writeDB(ctx, w)
	if err != nil {
		return a, fmt.Errorf("database: %w", err)
	}
	if err := b.writeGit(ctx, w); err != nil {
		return a, fmt.Errorf("git: %w", err)
	}
	if err := b.writeFiles(ctx, w, objs); err != nil {
		return a, fmt.Errorf("files: %w", err)
	}
	if err := w.tw.Close(); err != nil {
		return a, err
	}
	if err := gz.Close(); err != nil {
		return a, err
	}
	if err := tmp.Sync(); err != nil {
		return a, err
	}
	st, err := tmp.Stat()
	if err != nil {
		return a, err
	}
	if err := tmp.Close(); err != nil {
		return a, err
	}
	a = Archive{Name: "nitka-" + w.at.UTC().Format("20060102-150405") + ".tar.gz", Size: st.Size(), Created: w.at}
	return a, os.Rename(tmp.Name(), filepath.Join(b.Dir, a.Name))
}

type writer struct {
	tw *tar.Writer
	at time.Time
}

func (w *writer) add(name string, r io.Reader, size int64) error {
	h := &tar.Header{Name: name, Mode: 0o600, Size: size, ModTime: w.at, Typeflag: tar.TypeReg}
	if err := w.tw.WriteHeader(h); err != nil {
		return err
	}
	_, err := io.CopyN(w.tw, r, size)
	return err
}

func (w *writer) addBytes(name string, b []byte) error {
	return w.add(name, bytes.NewReader(b), int64(len(b)))
}

// addTemp adds a scratch file and removes it.
func (w *writer) addTemp(name string, f *os.File) error {
	defer os.Remove(f.Name())
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return w.add(name, f, st.Size())
}

type blobRef struct {
	space int64
	id    string
}

// writeDB dumps every table from one snapshot. It also returns the files to
// take, as of the same snapshot: git and storage only grow, so everything
// the database refers to is in them later.
func (b *Backup) writeDB(ctx context.Context, w *writer) ([]blobRef, error) {
	conn, err := b.Store.Pool().Acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	m := Manifest{Format: format, Created: w.at.UTC()}
	if err := tx.QueryRow(ctx, `SELECT version FROM schema_version`).Scan(&m.Schema); err != nil {
		return nil, err
	}
	mj, _ := json.MarshalIndent(m, "", "  ")
	if err := w.addBytes("manifest.json", mj); err != nil {
		return nil, err
	}
	if key, err := os.ReadFile(b.SecretFile); err == nil {
		if err := w.addBytes("secret.key", key); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	tables, err := tablesInOrder(ctx, tx)
	if err != nil {
		return nil, err
	}
	for i, t := range tables {
		f, err := os.CreateTemp("", "nitka-copy-*")
		if err != nil {
			return nil, err
		}
		if _, err := tx.Conn().PgConn().CopyTo(ctx, f, "COPY "+pgx.Identifier{t}.Sanitize()+" TO STDOUT"); err != nil {
			f.Close()
			os.Remove(f.Name())
			return nil, err
		}
		if err := w.addTemp(fmt.Sprintf("db/%02d-%s.copy", i, t), f); err != nil {
			return nil, err
		}
	}

	rows, err := tx.Query(ctx, `
		SELECT f.space_id, f.id::text FROM files f LEFT JOIN file_storage s ON s.space_id = f.space_id
		WHERE COALESCE(s.active, 'builtin') = 'builtin' ORDER BY f.space_id, f.created_at, f.id`)
	if err != nil {
		return nil, err
	}
	objs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (blobRef, error) {
		var o blobRef
		err := r.Scan(&o.space, &o.id)
		return o, err
	})
	if err != nil {
		return nil, err
	}
	return objs, tx.Commit(ctx)
}

// tablesInOrder lists the tables so that each comes after the tables it
// refers to.
func tablesInOrder(ctx context.Context, db store.DB) ([]string, error) {
	rows, err := db.Query(ctx, `SELECT tablename FROM pg_tables WHERE schemaname = 'public' AND tablename <> 'schema_version'`)
	if err != nil {
		return nil, err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	rows, err = db.Query(ctx, `
		SELECT a.relname::text, b.relname::text FROM pg_constraint c
		JOIN pg_class a ON a.oid = c.conrelid JOIN pg_class b ON b.oid = c.confrelid
		JOIN pg_namespace n ON n.oid = a.relnamespace
		WHERE c.contype = 'f' AND n.nspname = 'public' AND c.conrelid <> c.confrelid`)
	if err != nil {
		return nil, err
	}
	needs := map[string][]string{}
	err = forEach(rows, func(r pgx.Rows) error {
		var from, to string
		if err := r.Scan(&from, &to); err != nil {
			return err
		}
		needs[from] = append(needs[from], to)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	var order []string
	done := map[string]bool{}
	for len(order) < len(names) {
		n := len(order)
		for _, t := range names {
			if done[t] {
				continue
			}
			ready := true
			for _, d := range needs[t] {
				if !done[d] && slices.Contains(names, d) {
					ready = false
				}
			}
			if ready {
				done[t] = true
				order = append(order, t)
			}
		}
		if len(order) == n {
			return nil, errors.New("tables refer to each other in a circle")
		}
	}
	return order, nil
}

func forEach(rows pgx.Rows, fn func(pgx.Rows) error) error {
	defer rows.Close()
	for rows.Next() {
		if err := fn(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (b *Backup) writeGit(ctx context.Context, w *writer) error {
	head, err := b.Repo.Head(ctx)
	if err != nil || head == "" {
		return err
	}
	dir, err := os.MkdirTemp("", "nitka-bundle-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "main.bundle")
	if err := b.Repo.Bundle(ctx, path); err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	return w.addTemp("git/main.bundle", f)
}

func (b *Backup) writeFiles(ctx context.Context, w *writer, objs []blobRef) error {
	if b.Files == nil {
		return nil
	}
	for _, o := range objs {
		key := files.Key(o.space, o.id)
		r, err := b.Files.Get(ctx, key)
		if errors.Is(err, files.ErrNotFound) {
			// Deleted after the snapshot, or lost before it.
			continue
		}
		if err != nil {
			return err
		}
		size, err := r.Seek(0, io.SeekEnd)
		if err == nil {
			_, err = r.Seek(0, io.SeekStart)
		}
		if err == nil {
			err = w.add("files/"+key, r, size)
		}
		r.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// List returns the archives in Dir, newest first.
func (b *Backup) List() ([]Archive, error) {
	entries, err := os.ReadDir(b.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return []Archive{}, nil
	}
	if err != nil {
		return nil, err
	}
	res := []Archive{}
	for _, e := range entries {
		if !e.Type().IsRegular() || !nameRe.MatchString(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		at, _ := time.Parse("20060102-150405", e.Name()[len("nitka-"):len("nitka-")+15])
		res = append(res, Archive{Name: e.Name(), Size: info.Size(), Created: at})
	}
	sort.Slice(res, func(i, j int) bool { return res[i].Name > res[j].Name })
	return res, nil
}

// Prune deletes all but the newest keep archives.
func (b *Backup) Prune(keep int) error {
	all, err := b.List()
	if err != nil {
		return err
	}
	for i := keep; i < len(all); i++ {
		if err := os.Remove(filepath.Join(b.Dir, all[i].Name)); err != nil {
			return err
		}
		b.Log.Info("deleted old backup", "name", all[i].Name)
	}
	return nil
}

// Next is when the next scheduled backup is due, or nil when they are off.
func Next(st *store.BackupSettings, loc *time.Location) *time.Time {
	if st.Schedule == store.BackupOff {
		return nil
	}
	base := st.Since
	if st.LastAt != nil && st.LastAt.After(base) {
		base = *st.LastAt
		if st.Schedule == store.BackupWeekly {
			base = base.Add(6 * 24 * time.Hour)
		}
	}
	b := base.In(loc)
	t := time.Date(b.Year(), b.Month(), b.Day(), st.Hour, 0, 0, 0, loc)
	if !t.After(base) {
		t = t.AddDate(0, 0, 1)
	}
	return &t
}

// retryAfter is how long a failed scheduled backup waits to try again.
const retryAfter = time.Hour

// Run makes scheduled backups until ctx is done.
func (b *Backup) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if err := b.Tick(ctx); err != nil && ctx.Err() == nil && !errors.Is(err, ErrRunning) {
			b.Log.Error("backup", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (b *Backup) Tick(ctx context.Context) error {
	st, err := store.GetBackupSettings(ctx, b.Store.DB())
	if err != nil {
		return err
	}
	now := b.now()
	next := Next(st, time.Local)
	if next == nil || now.Before(*next) || (st.FailedAt != nil && now.Sub(*st.FailedAt) < retryAfter) {
		return nil
	}
	return b.Make(ctx)
}
