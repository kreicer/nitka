package mirror

import (
	"context"
	"encoding/base64"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nitka/internal/gitrepo"
	"nitka/internal/page"
	"nitka/internal/secret"
	"nitka/internal/store"
)

func TestAuthOf(t *testing.T) {
	for raw, want := range map[string]string{
		"https://github.com/acme/wiki.git":      AuthHTTPS,
		"ssh://git@github.com:22/acme/wiki.git": AuthSSH,
		"git@github.com:acme/wiki.git":          AuthSSH,
		"https://me:tok@github.com/acme/wiki":   "",
		"http://github.com/acme/wiki":           "",
		"file:///srv/wiki.git":                  "",
		"/srv/wiki.git":                         "",
		"ext::sh -c touch% /tmp/x":              "",
		"-oProxyCommand=x:y":                    "",
		"git@-oProxyCommand=x:y":                "",
		"https://github.com/":                   "",
	} {
		got, err := AuthOf(raw)
		if want == "" && err == nil {
			t.Errorf("%q accepted as %s", raw, got)
		}
		if want != "" && (err != nil || got != want) {
			t.Errorf("%q: %s %v, want %s", raw, got, err, want)
		}
	}
}

func TestNewKey(t *testing.T) {
	priv, pub, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(priv), "-----BEGIN OPENSSH PRIVATE KEY-----") || !strings.HasPrefix(pub, "ssh-ed25519 ") {
		t.Fatalf("key %q %q", priv[:40], pub)
	}
}

func TestHTTPSSendsTokenOnly(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	repo, err := gitrepo.Init(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	g := &Git{Protocols: "http"}
	err = g.Check(context.Background(), repo, Target{URL: srv.URL + "/wiki.git", Auth: AuthHTTPS, Username: "me", Token: "tok"})
	if err == nil || !strings.Contains(err.Error(), "did not accept") {
		t.Fatalf("check: %v", err)
	}
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("me:tok"))
	if len(got) == 0 || got[0] != want {
		t.Fatalf("authorization %q, want %q", got, want)
	}
}

type fixture struct {
	s      *Syncer
	repo   *gitrepo.Repo
	remote *gitrepo.Repo
	now    time.Time
}

// Tests need PostgreSQL: NITKA_TEST_DATABASE_URL=postgres://... go test ./...
func newFixture(t *testing.T) *fixture {
	t.Helper()
	url := os.Getenv("NITKA_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("NITKA_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	repo, err := gitrepo.Init(ctx, filepath.Join(t.TempDir(), "main.git"))
	if err != nil {
		t.Fatal(err)
	}
	remote, err := gitrepo.Init(ctx, filepath.Join(t.TempDir(), "remote.git"))
	if err != nil {
		t.Fatal(err)
	}
	sp, err := st.EnsureSpace(ctx, t.Name()+"-"+page.NewID(), repo.Dir)
	if err != nil {
		t.Fatal(err)
	}
	box, err := secret.Load(filepath.Join(t.TempDir(), "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{repo: repo, remote: remote, now: time.Now().Truncate(time.Microsecond)}
	f.s = &Syncer{
		Space: sp.ID, Repo: repo, Store: st, Box: box,
		Git: &Git{Protocols: "file"}, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now: func() time.Time { return f.now },
	}
	if err := store.SetRemote(ctx, st.DB(), sp.ID, remote.Dir, AuthHTTPS, "", nil); err != nil {
		t.Fatal(err)
	}
	return f
}

func commit(t *testing.T, r *gitrepo.Repo, path string) string {
	t.Helper()
	head, err := r.Head(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	c, err := r.Commit(context.Background(), head, []gitrepo.Change{{Path: path, Content: []byte(path)}},
		gitrepo.Identity{Name: "a", Email: "a@a"}, "add "+path)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (f *fixture) tick(t *testing.T) *store.Remote {
	t.Helper()
	ctx := context.Background()
	if err := f.s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	r, err := store.GetRemote(ctx, f.s.Store.DB(), f.s.Space)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestPushOverwritesRemote(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	first := commit(t, f.repo, "a.md")
	if r := f.tick(t); r.SyncedCommit != first || r.SyncError != "" || r.CheckedAt == nil {
		t.Fatalf("after first push: %+v", r)
	}
	commit(t, f.remote, "direct.md")
	second := commit(t, f.repo, "b.md")
	f.tick(t)
	if head, _ := f.remote.Head(ctx); head != second {
		t.Fatalf("remote head %s, want %s", head, second)
	}
	if _, ok, _ := f.remote.ReadFile(ctx, second, "direct.md"); ok {
		t.Fatal("a commit made on the remote survived")
	}
}

func TestFailuresBackOffThenStop(t *testing.T) {
	f := newFixture(t)
	ctx, db := context.Background(), f.s.Store.DB()
	missing := filepath.Join(t.TempDir(), "missing.git")
	store.SetRemote(ctx, db, f.s.Space, missing, AuthHTTPS, "", nil)
	head := commit(t, f.repo, "a.md")

	r := f.tick(t)
	if r.Failures != 1 || r.SyncError == "" || !r.NextAttempt.Equal(f.now.Add(time.Minute)) {
		t.Fatalf("first failure: %+v", r)
	}
	if r = f.tick(t); r.Failures != 1 {
		t.Fatalf("tried again before the delay: %d", r.Failures)
	}
	for n := 2; n < MaxFailures; n++ {
		f.now = *r.NextAttempt
		r = f.tick(t)
		want := min(time.Minute<<(n-1), time.Hour)
		if r.Failures != n || !r.NextAttempt.Equal(f.now.Add(want)) {
			t.Fatalf("failure %d: %d, next in %v, want %v", n, r.Failures, r.NextAttempt.Sub(f.now), want)
		}
	}
	f.now = *r.NextAttempt
	if r = f.tick(t); r.Failures != MaxFailures || r.NextAttempt != nil {
		t.Fatalf("did not stop: %+v", r)
	}
	f.now = f.now.Add(24 * time.Hour)
	if r = f.tick(t); r.Failures != MaxFailures || r.FailedCommit != head {
		t.Fatalf("tried while stopped: %+v", r)
	}
	commit(t, f.repo, "b.md")
	if r = f.tick(t); r.Failures != MaxFailures+1 {
		t.Fatalf("a new commit was not tried: %d", r.Failures)
	}

	// The admin fixes the address in place and retries by hand.
	if _, err := gitrepo.Init(ctx, missing); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	r, _ = store.GetRemote(ctx, db, f.s.Space)
	if r.Failures != 0 || r.SyncError != "" || r.SyncedCommit == "" {
		t.Fatalf("after retry: %+v", r)
	}
}

func TestCheckRecordsConnection(t *testing.T) {
	f := newFixture(t)
	ctx, db := context.Background(), f.s.Store.DB()
	if r := f.tick(t); r.CheckedAt == nil || r.CheckError != "" {
		t.Fatalf("check of an empty wiki: %+v", r)
	}
	store.SetRemote(ctx, db, f.s.Space, filepath.Join(t.TempDir(), "missing.git"), AuthHTTPS, "", nil)
	if err := f.s.CheckNow(ctx); err != nil {
		t.Fatal(err)
	}
	if r, _ := store.GetRemote(ctx, db, f.s.Space); r.CheckError == "" {
		t.Fatal("a missing remote passed the check")
	}
}
