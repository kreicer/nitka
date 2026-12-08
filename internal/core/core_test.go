package core

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"nitka/internal/gitrepo"
	"nitka/internal/page"
	"nitka/internal/store"
)

// Tests need PostgreSQL: NITKA_TEST_DATABASE_URL=postgres://... go test ./...
func newSpace(t *testing.T) *Space {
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
	dir := t.TempDir()
	repo, err := gitrepo.Init(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	sp, err := st.EnsureSpace(ctx, t.Name()+"-"+page.NewID(), dir)
	if err != nil {
		t.Fatal(err)
	}
	return &Space{ID: sp.ID, Repo: repo, Store: st, System: gitrepo.Identity{Name: "nitka", Email: "nitka@nitka.local"}}
}

func mustCreate(t *testing.T, s *Space, title, body string, deps ...string) string {
	t.Helper()
	id, err := s.Create(context.Background(), "alice", NewPage{Title: title, Domain: "infra", Body: body, DependsOn: deps})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func setBody(t *testing.T, s *Space, id, body string) {
	t.Helper()
	err := s.Update(context.Background(), "bob", id, "edit", func(_ string, p *page.Page) error {
		p.Body = body
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func current(t *testing.T, s *Space, id string) *page.Page {
	t.Helper()
	ctx := context.Background()
	head, _ := s.Repo.Head(ctx)
	p, _, err := s.Find(ctx, head, id)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func depState(t *testing.T, s *Space, id, dep string) string {
	t.Helper()
	for _, d := range current(t, s, id).DependsOn {
		if d.ID == dep {
			return d.State
		}
	}
	return "absent"
}

func techCommits(t *testing.T, s *Space) int {
	t.Helper()
	head, _ := s.Repo.Head(context.Background())
	lines, err := s.Repo.Log(context.Background(), head)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, l := range lines {
		if strings.Contains(l, TechPrefix) {
			n++
		}
	}
	return n
}

func TestContentChangeMarksDependent(t *testing.T) {
	s := newSpace(t)
	b := mustCreate(t, s, "Адреса серверов", "vpn1.example.com\n")
	a := mustCreate(t, s, "Как подключиться к VPN", "Подключитесь к адресу из списка.\n", b)
	if p := current(t, s, a); p.Freshness != page.Current {
		t.Fatalf("new page is %s", p.Freshness)
	}

	setBody(t, s, b, "vpn2.example.com\n")

	if p := current(t, s, a); p.Freshness != page.PossiblyOutdated || p.DependsOn[0].State != page.StateChanged {
		t.Fatalf("A not marked: %+v", p)
	}
	head, _ := s.Repo.Head(context.Background())
	subj, _ := s.Repo.Subject(context.Background(), head)
	if !strings.HasPrefix(subj, TechPrefix) {
		t.Fatalf("mark is not a technical commit: %q", subj)
	}
	if n := techCommits(t, s); n != 1 {
		t.Fatalf("%d technical commits, want 1", n)
	}
}

func TestEditAddsStubCreatedDuringEdit(t *testing.T) {
	s := newSpace(t)
	ctx := context.Background()
	a := mustCreate(t, s, "Как деплоить", "Собрать и выкатить.\n")
	e, base, err := s.Source(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	stub, err := s.Create(ctx, "alice", NewPage{Title: "Реестр образов", Domain: "infra"})
	if err != nil {
		t.Fatal(err)
	}
	e.DependsOn = []string{stub}
	if _, err := s.SaveEdit(ctx, "alice", a, base, e); err != nil {
		t.Fatal(err)
	}
	if st := depState(t, s, a, stub); st != page.StateOK {
		t.Fatalf("stub dependency is %s", st)
	}
}

func TestDependencyAddedToOldDraftIsCurrent(t *testing.T) {
	s := newSpace(t)
	ctx := context.Background()
	a := mustCreate(t, s, "Как деплоить", "Собрать и выкатить.\n")
	b := mustCreate(t, s, "Реестр образов", "registry1\n")
	e, base, err := s.Source(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	setBody(t, s, b, "registry2\n")
	e.DependsOn = []string{b}
	if _, err := s.SaveEdit(ctx, "alice", a, base, e); err != nil {
		t.Fatal(err)
	}
	if p := current(t, s, a); p.Freshness != page.Current || p.DependsOn[0].State != page.StateOK {
		t.Fatalf("new dependency marked: %+v", p)
	}
}

func TestDomainStyle(t *testing.T) {
	s := newSpace(t)
	ctx := context.Background()
	mustCreate(t, s, "VPN", "Текст.\n")
	if err := s.SetDomain(ctx, "bob", "infra", DomainStyle{Color: "magenta"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad color accepted: %v", err)
	}
	if err := s.SetDomain(ctx, "bob", "infra", DomainStyle{Icon: "ph:cloud", Color: "blue"}); err != nil {
		t.Fatal(err)
	}
	ds, err := s.Domains(ctx)
	if err != nil || ds["infra"] != (DomainStyle{Icon: "ph:cloud", Color: "blue"}) {
		t.Fatalf("domains %+v %v", ds, err)
	}
	mustCreate(t, s, "Адреса серверов", "vpn1\n")
	if err := s.SetDomain(ctx, "bob", "infra", DomainStyle{}); err != nil {
		t.Fatal(err)
	}
	if ds, _ := s.Domains(ctx); len(ds) != 0 {
		t.Fatalf("style not removed: %+v", ds)
	}
}

func TestHistoryStopsAtCreation(t *testing.T) {
	s := newSpace(t)
	ctx := context.Background()
	mustCreate(t, s, "Адреса серверов", "")
	b := mustCreate(t, s, "Адреса сервисов", "")
	cs, err := s.History(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 1 || !strings.Contains(cs[0].Subject, "Адреса сервисов") {
		t.Fatalf("history %+v", cs)
	}
}

func TestIconEdit(t *testing.T) {
	s := newSpace(t)
	ctx := context.Background()
	b := mustCreate(t, s, "Адреса серверов", "vpn1\n")
	a := mustCreate(t, s, "VPN", "Текст.\n", b)
	e, base, err := s.Source(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	e.Icon = "ph:../etc"
	if _, err := s.SaveEdit(ctx, "bob", b, base, e); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad icon accepted: %v", err)
	}
	e.Icon = "ph:rocket-launch"
	if _, err := s.SaveEdit(ctx, "bob", b, base, e); err != nil {
		t.Fatal(err)
	}
	if p := current(t, s, b); p.Icon != "ph:rocket-launch" {
		t.Fatalf("icon %q", p.Icon)
	}
	if v, err := s.View(ctx, a); err != nil || v.DependsOn[0].Icon != "ph:rocket-launch" {
		t.Fatalf("dependency icon not indexed: %+v %v", v, err)
	}
	if st := depState(t, s, a, b); st != page.StateOK {
		t.Fatalf("icon change marked dependent: %s", st)
	}
}

func TestReplacedRepositoryRebuildsIndex(t *testing.T) {
	s := newSpace(t)
	ctx := context.Background()
	mustCreate(t, s, "Старая страница", "Текст.\n")
	repo, err := gitrepo.Init(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.Repo = repo
	if err := s.Process(ctx); err != nil {
		t.Fatal(err)
	}
	refs, err := s.List(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 0 {
		t.Fatalf("index kept %d pages of the old repository", len(refs))
	}
	mustCreate(t, s, "Новая страница", "Текст.\n")
}

func TestMetadataAndFormattingDoNotMark(t *testing.T) {
	s := newSpace(t)
	ctx := context.Background()
	b := mustCreate(t, s, "Адреса серверов", "Серверы:\n\n* vpn1\n* vpn2\n")
	a := mustCreate(t, s, "VPN", "Текст.\n", b)

	err := s.Update(ctx, "bob", b, "meta", func(_ string, p *page.Page) error {
		p.Title = "Адреса VPN-серверов"
		p.Summary = "Список адресов."
		p.Answers = []string{"Какие адреса у VPN?"}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	setBody(t, s, b, "Серверы:\n\n- vpn1\n- vpn2\n")

	if st := depState(t, s, a, b); st != page.StateOK {
		t.Fatalf("dependency state %s after metadata and formatting edits", st)
	}
	if n := techCommits(t, s); n != 0 {
		t.Fatalf("%d technical commits, want 0", n)
	}
}

func TestPageLinkEditSavesWithoutMarking(t *testing.T) {
	s := newSpace(t)
	c := mustCreate(t, s, "Volumes", "Тома.\n")
	b := mustCreate(t, s, "Адреса серверов", "См. страницу про volumes.\n")
	a := mustCreate(t, s, "VPN", "Текст.\n", b)

	setBody(t, s, b, "См. страницу про [volumes](/p/"+c+").\n")

	if !strings.Contains(current(t, s, b).Body, "/p/"+c) {
		t.Fatal("link-only edit was not saved")
	}
	if st := depState(t, s, a, b); st != page.StateOK {
		t.Fatalf("dependency state %s after adding a wiki link", st)
	}
	setBody(t, s, b, "См. страницу про [volumes](https://example.com/volumes).\n")
	if st := depState(t, s, a, b); st != page.StateChanged {
		t.Fatalf("dependency state %s after adding an external link", st)
	}
}

func TestEditDoesNotClearAckClearsWithoutCascade(t *testing.T) {
	s := newSpace(t)
	ctx := context.Background()
	c := mustCreate(t, s, "C", "c1\n")
	b := mustCreate(t, s, "B", "b1\n")
	a := mustCreate(t, s, "A", "a1\n", b)
	z := mustCreate(t, s, "Z", "z1\n", a)
	if err := s.Update(ctx, "alice", b, "dep", func(base string, p *page.Page) error {
		p.DependsOn = append(p.DependsOn, page.Dependency{ID: c, Reviewed: base})
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	setBody(t, s, b, "b2\n")
	if st := depState(t, s, a, b); st != page.StateChanged {
		t.Fatalf("A->B is %s", st)
	}

	setBody(t, s, a, "a2, опечатка исправлена\n")
	if st := depState(t, s, a, b); st != page.StateChanged {
		t.Fatalf("editing A cleared the mark: %s", st)
	}
	if st := depState(t, s, z, a); st != page.StateChanged {
		t.Fatalf("Z must be marked by the content edit of A, got %s", st)
	}
	if err := s.Ack(ctx, "carol", z, a); err != nil {
		t.Fatal(err)
	}
	commitsBefore := techCommits(t, s)

	if err := s.Ack(ctx, "carol", a, b); err != nil {
		t.Fatal(err)
	}
	if p := current(t, s, a); p.Freshness != page.Current || p.DependsOn[0].State != page.StateOK {
		t.Fatalf("ack did not clear: %+v", p)
	}
	if st := depState(t, s, z, a); st != page.StateOK {
		t.Fatalf("ack of A marked Z: %s", st)
	}
	if st := depState(t, s, b, c); st != page.StateOK {
		t.Fatalf("B->C is %s", st)
	}
	if n := techCommits(t, s); n != commitsBefore {
		t.Fatalf("ack produced %d technical commits", n-commitsBefore)
	}
}

func TestMoveIsNotDelete(t *testing.T) {
	s := newSpace(t)
	ctx := context.Background()
	b := mustCreate(t, s, "Адреса серверов", "vpn1\n")
	a := mustCreate(t, s, "VPN", "Текст.\n", b)
	oldPath := current(t, s, b).Path()

	if err := s.Update(ctx, "bob", b, "move", func(_ string, p *page.Page) error {
		p.Domain = "network"
		p.Title = "Адреса"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	head, _ := s.Repo.Head(ctx)
	if _, ok, _ := s.Repo.ReadFile(ctx, head, oldPath); ok {
		t.Fatal("old file is still there")
	}
	if p := current(t, s, b); !strings.HasPrefix(p.Path(), "network/adresa--") {
		t.Fatalf("path %s", p.Path())
	}
	if st := depState(t, s, a, b); st != page.StateOK {
		t.Fatalf("move made dependency %s", st)
	}
}

func TestDeleteMarksAndAckRemoves(t *testing.T) {
	s := newSpace(t)
	ctx := context.Background()
	b := mustCreate(t, s, "B", "b\n")
	a := mustCreate(t, s, "A", "a\n", b)
	if err := s.Delete(ctx, "bob", b); err != nil {
		t.Fatal(err)
	}
	if st := depState(t, s, a, b); st != page.StateDeleted {
		t.Fatalf("state %s", st)
	}
	if err := s.Ack(ctx, "bob", a, b); err != nil {
		t.Fatal(err)
	}
	if p := current(t, s, a); len(p.DependsOn) != 0 || p.Freshness != page.Current {
		t.Fatalf("after ack: %+v", p)
	}
}

var errKilled = errors.New("killed")

func TestCrashBetweenCommitAndMark(t *testing.T) {
	s := newSpace(t)
	ctx := context.Background()
	b := mustCreate(t, s, "B", "b1\n")
	a := mustCreate(t, s, "A", "a\n", b)

	s.AfterUserCommit = func() error { return errKilled }
	err := s.Update(ctx, "bob", b, "edit", func(_ string, p *page.Page) error { p.Body = "b2\n"; return nil })
	if !errors.Is(err, errKilled) {
		t.Fatalf("got %v", err)
	}
	s.AfterUserCommit = nil
	if st := depState(t, s, a, b); st != page.StateOK {
		t.Fatalf("marked before processing: %s", st)
	}

	if err := s.Process(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Process(ctx); err != nil {
		t.Fatal(err)
	}
	if st := depState(t, s, a, b); st != page.StateChanged {
		t.Fatalf("not marked after restart: %s", st)
	}
	if n := techCommits(t, s); n != 1 {
		t.Fatalf("%d technical commits, want 1", n)
	}
}

func TestCrashAfterTechCommit(t *testing.T) {
	s := newSpace(t)
	ctx := context.Background()
	b := mustCreate(t, s, "B", "b1\n")
	a := mustCreate(t, s, "A", "a\n", b)

	s.AfterTechCommit = func() error { return errKilled }
	if err := s.Update(ctx, "bob", b, "edit", func(_ string, p *page.Page) error { p.Body = "b2\n"; return nil }); !errors.Is(err, errKilled) {
		t.Fatalf("got %v", err)
	}
	s.AfterTechCommit = nil

	if err := s.Process(ctx); err != nil {
		t.Fatal(err)
	}
	if st := depState(t, s, a, b); st != page.StateChanged {
		t.Fatalf("state %s", st)
	}
	if n := techCommits(t, s); n != 1 {
		t.Fatalf("%d technical commits, want 1", n)
	}
	ip, err := store.GetPage(ctx, s.Store.DB(), s.ID, a)
	if err != nil || ip.Freshness != page.PossiblyOutdated {
		t.Fatalf("index: %+v %v", ip, err)
	}
}

func TestConcurrentEditsMerge(t *testing.T) {
	s := newSpace(t)
	ctx := context.Background()
	a := mustCreate(t, s, "A", "one\ntwo\nthree\nfour\nfive\n")
	base, _ := s.Repo.Head(ctx)
	mine := current(t, s, a)
	mine.Body = "ONE\ntwo\nthree\nfour\nfive\n"

	err := s.Update(ctx, "bob", a, "theirs", func(_ string, p *page.Page) error {
		p.Body = "one\ntwo\nthree\nfour\nFIVE\n"
		p.Summary = "описание"
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(ctx, "alice", base, mine, "mine"); err != nil {
		t.Fatal(err)
	}
	p := current(t, s, a)
	if p.Body != "ONE\ntwo\nthree\nfour\nFIVE\n" || p.Summary != "описание" {
		t.Fatalf("merged: %+v", p)
	}
}

func TestRebuildMatchesIncremental(t *testing.T) {
	s := newSpace(t)
	ctx := context.Background()
	b := mustCreate(t, s, "B", "b1\n")
	a := mustCreate(t, s, "A", "a\n", b)
	setBody(t, s, b, "b2\n")
	before, _ := store.GetPage(ctx, s.Store.DB(), s.ID, a)
	if err := s.Rebuild(ctx); err != nil {
		t.Fatal(err)
	}
	after, _ := store.GetPage(ctx, s.Store.DB(), s.ID, a)
	if before.Freshness != after.Freshness || before.ContentHash != after.ContentHash || before.Path != after.Path {
		t.Fatalf("before %+v after %+v", before, after)
	}
	if n := techCommits(t, s); n != 1 {
		t.Fatalf("rebuild committed: %d technical commits", n)
	}
}

func TestRenameDomain(t *testing.T) {
	s := newSpace(t)
	ctx := context.Background()
	a := mustCreate(t, s, "VPN", "Текст.\n")
	if err := s.SetDomain(ctx, "bob", "infra", DomainStyle{Icon: "ph:cloud"}); err != nil {
		t.Fatal(err)
	}
	if err := s.RenameDomain(ctx, "bob", "infra", "Инфраструктура"); err != nil {
		t.Fatal(err)
	}
	p := current(t, s, a)
	if p.Domain != "Инфраструктура" {
		t.Fatalf("domain %q", p.Domain)
	}
	_, path, err := s.Find(ctx, func() string { h, _ := s.Repo.Head(ctx); return h }(), a)
	if err != nil || path != p.Path() {
		t.Fatalf("file not moved: %q %v", path, err)
	}
	if ds, _ := s.Domains(ctx); ds["Инфраструктура"].Icon != "ph:cloud" || len(ds) != 1 {
		t.Fatalf("style not moved: %+v", ds)
	}
	if p.Freshness != page.Current {
		t.Fatalf("rename marked the page: %s", p.Freshness)
	}
}
