package backup

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"nitka/internal/core"
	"nitka/internal/files"
	"nitka/internal/gitrepo"
	"nitka/internal/page"
	"nitka/internal/store"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// newDB makes an empty database of its own: a restore drops the schema, so
// the database other packages test in is not used.
func newDB(t *testing.T) string {
	t.Helper()
	base := os.Getenv("NITKA_TEST_DATABASE_URL")
	if base == "" {
		t.Skip("NITKA_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	name := "nitka_bk_" + strings.ToLower(page.NewID())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Exec(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)") })
	u, _ := url.Parse(base)
	u.Path = "/" + name
	return u.String()
}

type server struct {
	url    string
	st     *store.Store
	space  *core.Space
	files  files.Dir
	secret string
	repo   string
}

func newServer(t *testing.T) *server {
	t.Helper()
	s := &server{url: newDB(t), files: files.Dir(t.TempDir())}
	dir := t.TempDir()
	s.secret, s.repo = filepath.Join(dir, "secret.key"), filepath.Join(dir, "main.git")
	s.open(t)
	return s
}

func (s *server) open(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, s.url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	repo, err := gitrepo.Init(ctx, s.repo)
	if err != nil {
		t.Fatal(err)
	}
	sp, err := st.EnsureSpace(ctx, "main", s.repo)
	if err != nil {
		t.Fatal(err)
	}
	s.st = st
	s.space = &core.Space{ID: sp.ID, Repo: repo, Store: st, System: gitrepo.Identity{Name: "nitka", Email: "n@n"}, Log: quiet}
}

func (s *server) target(force bool) Target {
	return Target{DatabaseURL: s.url, RepoDir: s.repo, Files: s.files, SecretFile: s.secret, Force: force, Log: quiet}
}

func TestBackupAndRestore(t *testing.T) {
	ctx := context.Background()
	src := newServer(t)
	os.WriteFile(src.secret, []byte("source-key\n"), 0o600)
	u, err := store.RegisterFirstAdmin(ctx, src.st.DB(), src.space.ID, "anna", "hash")
	if err != nil {
		t.Fatal(err)
	}
	id, err := src.space.Create(ctx, "anna", core.NewPage{Title: "Сеть", Domain: "infra", Body: "Текст"})
	if err != nil {
		t.Fatal(err)
	}
	if err := src.space.Process(ctx); err != nil {
		t.Fatal(err)
	}
	f := &store.File{ID: files.NewID(), Name: "a.txt", Mime: "text/plain", Size: 5, SHA256: "x"}
	src.files.Put(ctx, files.Key(src.space.ID, f.ID), strings.NewReader("hello"), 5, f.Mime)
	if err := store.AddFile(ctx, src.st.DB(), src.space.ID, f, u.ID); err != nil {
		t.Fatal(err)
	}

	b := &Backup{Store: src.st, Repo: src.space.Repo, Files: src.files, SecretFile: src.secret, Dir: t.TempDir(), Log: quiet}
	a, err := b.Create(ctx)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(b.Dir, a.Name)
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o600 || a.Size == 0 {
		t.Fatalf("archive %v %v", st, err)
	}

	// A new server: started once, so it has its own key, space and commit.
	dst := newServer(t)
	os.WriteFile(dst.secret, []byte("new-key\n"), 0o600)
	if err := dst.space.EnsureAgentsGuide(ctx); err != nil {
		t.Fatal(err)
	}
	dst.st.Close()
	if err := Restore(ctx, path, dst.target(false)); err != nil {
		t.Fatal(err)
	}
	dst.open(t)

	if key, _ := os.ReadFile(dst.secret); string(key) != "source-key\n" {
		t.Fatalf("key %q", key)
	}
	if m, _ := store.MemberByLogin(ctx, dst.st.DB(), dst.space.ID, "anna"); m == nil || m.Role != "admin" {
		t.Fatalf("member %+v", m)
	}
	head, _ := dst.space.Repo.Head(ctx)
	if p, _, err := dst.space.Find(ctx, head, id); err != nil || p.Title != "Сеть" {
		t.Fatalf("page %v %v", p, err)
	}
	r, err := dst.files.Get(ctx, files.Key(dst.space.ID, f.ID))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(r)
	r.Close()
	if string(got) != "hello" {
		t.Fatalf("file %q", got)
	}
	if _, err := store.RegisterFirstAdmin(ctx, dst.st.DB(), dst.space.ID, "boris", "hash"); err == nil {
		t.Fatal("a second first admin")
	}
	var next int64
	dst.st.DB().QueryRow(ctx, `INSERT INTO users (login, password_hash) VALUES ('boris', 'h') RETURNING id`).Scan(&next)
	if next <= u.ID {
		t.Fatalf("sequence not moved past restored ids: %d", next)
	}

	dst.st.Close()
	if err := Restore(ctx, path, dst.target(false)); !errors.Is(err, ErrNotEmpty) {
		t.Fatalf("restore over a wiki with users: %v", err)
	}
	broken := filepath.Join(t.TempDir(), "broken.tar.gz")
	raw, _ := os.ReadFile(path)
	os.WriteFile(broken, raw[:len(raw)/2], 0o600)
	if err := Restore(ctx, broken, dst.target(true)); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Fatalf("damaged archive: %v", err)
	}
	if err := Restore(ctx, path, dst.target(true)); err != nil {
		t.Fatalf("forced restore: %v", err)
	}
	dst.open(t)
	if m, _ := store.MemberByLogin(ctx, dst.st.DB(), dst.space.ID, "boris"); m != nil {
		t.Fatal("forced restore kept data made after the backup")
	}
}

func TestPruneKeepsNewest(t *testing.T) {
	b := &Backup{Dir: t.TempDir(), Log: quiet}
	for _, n := range []string{"nitka-20261201-030000.tar.gz", "nitka-20261202-030000.tar.gz", "nitka-20261203-030000.tar.gz", "notes.txt"} {
		os.WriteFile(filepath.Join(b.Dir, n), []byte("x"), 0o600)
	}
	if err := b.Prune(2); err != nil {
		t.Fatal(err)
	}
	left, _ := b.List()
	if len(left) != 2 || left[0].Name != "nitka-20261203-030000.tar.gz" || left[1].Name != "nitka-20261202-030000.tar.gz" {
		t.Fatalf("left %v", left)
	}
	if _, err := os.Stat(filepath.Join(b.Dir, "notes.txt")); err != nil {
		t.Fatal("pruned a file that is not a backup")
	}
}

func TestNext(t *testing.T) {
	loc := time.UTC
	at := func(s string) time.Time { v, _ := time.Parse("2006-01-02 15:04", s); return v }
	ptr := func(v time.Time) *time.Time { return &v }
	for _, c := range []struct {
		st   store.BackupSettings
		want string
	}{
		{store.BackupSettings{Schedule: "daily", Hour: 3, Since: at("2026-12-06 01:00")}, "2026-12-06 03:00"},
		{store.BackupSettings{Schedule: "daily", Hour: 3, Since: at("2026-12-06 04:00")}, "2026-12-07 03:00"},
		{store.BackupSettings{Schedule: "daily", Hour: 3, Since: at("2026-12-01 00:00"), LastAt: ptr(at("2026-12-06 03:00"))}, "2026-12-07 03:00"},
		{store.BackupSettings{Schedule: "weekly", Hour: 3, Since: at("2026-12-01 00:00"), LastAt: ptr(at("2026-12-06 03:00"))}, "2026-12-13 03:00"},
		{store.BackupSettings{Schedule: "weekly", Hour: 3, Since: at("2026-12-06 05:00"), LastAt: ptr(at("2026-12-06 03:00"))}, "2026-12-07 03:00"},
	} {
		if got := Next(&c.st, loc); got == nil || !got.Equal(at(c.want)) {
			t.Errorf("%+v: %v, want %s", c.st, got, c.want)
		}
	}
	if Next(&store.BackupSettings{Schedule: "off"}, loc) != nil {
		t.Error("off has a next backup")
	}
}
