// Package core implements pages, dependencies and freshness marks of one space
// on top of the git repository and the PostgreSQL index.
package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"nitka/internal/gitrepo"
	"nitka/internal/page"
	"nitka/internal/store"
)

// TechPrefix starts the message of every technical commit.
const TechPrefix = "nitka-system: "

var (
	ErrNotFound = errors.New("core: page not found")
	errRetry    = errors.New("core: retry")
)

type Space struct {
	ID     int64
	Repo   *gitrepo.Repo
	Store  *store.Store
	System gitrepo.Identity
	Log    *slog.Logger

	// Crash points for tests: when set and returning an error, the operation
	// stops right there, as if the process was killed.
	AfterUserCommit func() error
	AfterTechCommit func() error
}

type agentKey struct{}

// ViaAgent marks the edits made with ctx as made by an AI agent on behalf of
// the user; name is the name of the key. Their commits say so in a trailer.
func ViaAgent(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, agentKey{}, name)
}

func agentMessage(ctx context.Context, msg string) string {
	name, _ := ctx.Value(agentKey{}).(string)
	if name == "" {
		return msg
	}
	return msg + "\n\nNitka-Agent: " + strings.Join(strings.Fields(name), " ")
}

func UserIdentity(login string) gitrepo.Identity {
	return gitrepo.Identity{Name: login, Email: login + "@nitka.local"}
}

func (s *Space) log() *slog.Logger {
	if s.Log == nil {
		return slog.Default()
	}
	return s.Log
}

// Find returns the page with id at commit and its path.
func (s *Space) Find(ctx context.Context, commit, id string) (*page.Page, string, error) {
	if commit == "" {
		return nil, "", ErrNotFound
	}
	if ip, err := store.GetPage(ctx, s.Store.DB(), s.ID, id); err == nil && ip != nil {
		if p, ok := s.readPage(ctx, commit, ip.Path); ok && p.ID == id {
			return p, ip.Path, nil
		}
	}
	paths, err := s.Repo.GrepFiles(ctx, commit, id)
	if err != nil {
		return nil, "", err
	}
	for _, path := range paths {
		if p, ok := s.readPage(ctx, commit, path); ok && p.ID == id {
			return p, path, nil
		}
	}
	return nil, "", ErrNotFound
}

func (s *Space) readPage(ctx context.Context, commit, path string) (*page.Page, bool) {
	if !strings.HasSuffix(path, ".md") {
		return nil, false
	}
	data, ok, err := s.Repo.ReadFile(ctx, commit, path)
	if err != nil || !ok {
		return nil, false
	}
	p, err := page.Parse(data)
	if err != nil || p.ID == "" {
		return nil, false
	}
	return p, true
}

type NewPage struct {
	Title     string
	Icon      string
	Domain    string
	Summary   string
	Answers   []string
	Body      string
	DependsOn []string
}

func (s *Space) Create(ctx context.Context, author string, np NewPage) (string, error) {
	if err := s.Process(ctx); err != nil {
		return "", err
	}
	head, err := s.Repo.Head(ctx)
	if err != nil {
		return "", err
	}
	if np.Icon != "" && !iconRe.MatchString(np.Icon) {
		return "", fmt.Errorf("%w: unknown icon %q", ErrInvalid, np.Icon)
	}
	p := &page.Page{ID: page.NewID(), Title: np.Title, Icon: np.Icon, Author: author, Domain: np.Domain,
		Summary: np.Summary, Answers: np.Answers, Body: np.Body}
	for _, dep := range np.DependsOn {
		if _, _, err := s.Find(ctx, head, dep); errors.Is(err, ErrNotFound) {
			return "", fmt.Errorf("%w: related page %s not found", ErrInvalid, dep)
		} else if err != nil {
			return "", err
		}
		p.DependsOn = append(p.DependsOn, page.Dependency{ID: dep, Reviewed: head})
	}
	if _, err := s.save(ctx, author, head, nil, p, "Created page \""+p.Title+"\""); err != nil {
		return "", err
	}
	return p.ID, nil
}

// Update edits a page starting from the current head. fn gets the commit the
// edit is based on.
func (s *Space) Update(ctx context.Context, user, id, msg string, fn func(base string, p *page.Page) error) error {
	if err := s.Process(ctx); err != nil {
		return err
	}
	head, err := s.Repo.Head(ctx)
	if err != nil {
		return err
	}
	base, _, err := s.Find(ctx, head, id)
	if err != nil {
		return err
	}
	ours := clone(base)
	if err := fn(head, ours); err != nil {
		return err
	}
	_, err = s.save(ctx, user, head, base, ours, msg)
	return err
}

// ConflictError is returned when ours and the current version of the page
// changed the same field or the same lines of text.
type ConflictError struct {
	*page.Conflict
	Theirs string // commit with the version the wiki keeps
}

// Save writes ours, an edit of the page as it was at baseCommit. If the page
// changed since then, both versions are merged part by part. It returns the
// new commit, or "" if the result does not differ from the current page in
// anything but Markdown formatting.
func (s *Space) Save(ctx context.Context, user, baseCommit string, ours *page.Page, msg string) (string, error) {
	base, _, err := s.Find(ctx, baseCommit, ours.ID)
	if err != nil {
		return "", err
	}
	return s.save(ctx, user, baseCommit, base, ours, msg)
}

func (s *Space) save(ctx context.Context, user, baseCommit string, base, ours *page.Page, msg string) (string, error) {
	for {
		head, err := s.Repo.Head(ctx)
		if err != nil {
			return "", err
		}
		next := ours
		var changes []gitrepo.Change
		if base != nil {
			cur, curPath, err := s.Find(ctx, head, ours.ID)
			if err != nil {
				return "", err
			}
			if head != baseCommit {
				next, err = page.Merge(base, ours, cur, s.mergeText(ctx))
				var c *page.Conflict
				if errors.As(err, &c) {
					return "", &ConflictError{Conflict: c, Theirs: head}
				}
				if err != nil {
					return "", err
				}
			}
			next = clone(next)
			if same, err := sameContent(cur, next); err != nil {
				return "", err
			} else if same {
				return "", nil
			}
			if curPath != next.Path() {
				changes = append(changes, gitrepo.Change{Path: curPath, Delete: true})
			}
		}
		if err := s.recompute(ctx, s.Store.DB(), next); err != nil {
			return "", err
		}
		changes = append(changes, gitrepo.Change{Path: next.Path(), Content: next.Format()})

		commit, err := s.Repo.Commit(ctx, head, changes, UserIdentity(user), agentMessage(ctx, msg))
		if errors.Is(err, gitrepo.ErrRefMoved) {
			continue
		}
		if err != nil {
			return "", err
		}
		if s.AfterUserCommit != nil {
			if err := s.AfterUserCommit(); err != nil {
				return "", err
			}
		}
		return commit, s.Process(ctx)
	}
}

// sameContent reports whether b differs from a only in Markdown formatting
// and in system fields.
func sameContent(a, b *page.Page) (bool, error) {
	if a.Title != b.Title || a.Icon != b.Icon || a.Author != b.Author || a.Domain != b.Domain || a.Summary != b.Summary ||
		!slices.Equal(a.Answers, b.Answers) || len(a.DependsOn) != len(b.DependsOn) {
		return false, nil
	}
	for i := range a.DependsOn {
		if a.DependsOn[i].ID != b.DependsOn[i].ID || a.DependsOn[i].Reviewed != b.DependsOn[i].Reviewed {
			return false, nil
		}
	}
	return page.SameText(a.Body, b.Body)
}

func (s *Space) Delete(ctx context.Context, user, id string) error {
	if err := s.Process(ctx); err != nil {
		return err
	}
	for {
		head, err := s.Repo.Head(ctx)
		if err != nil {
			return err
		}
		p, path, err := s.Find(ctx, head, id)
		if err != nil {
			return err
		}
		_, err = s.Repo.Commit(ctx, head, []gitrepo.Change{{Path: path, Delete: true}},
			UserIdentity(user), "Deleted page \""+p.Title+"\"")
		if errors.Is(err, gitrepo.ErrRefMoved) {
			continue
		}
		if err != nil {
			return err
		}
		if s.AfterUserCommit != nil {
			if err := s.AfterUserCommit(); err != nil {
				return err
			}
		}
		return s.Process(ctx)
	}
}

// Ack confirms that page id is still current with respect to dependency dep:
// a changed dependency gets reviewed at the current head, a deleted one is
// removed from depends_on.
func (s *Space) Ack(ctx context.Context, user, id, dep string) error {
	name := dep
	if d, err := store.GetPage(ctx, s.Store.DB(), s.ID, dep); err != nil {
		return err
	} else if d != nil {
		name = d.Title
	}
	return s.Update(ctx, user, id, "Checked against \""+name+"\"", func(base string, p *page.Page) error {
		i := slices.IndexFunc(p.DependsOn, func(d page.Dependency) bool { return d.ID == dep })
		if i < 0 {
			return fmt.Errorf("%w: page %s does not rely on %s", ErrInvalid, id, dep)
		}
		if _, _, err := s.Find(ctx, base, dep); errors.Is(err, ErrNotFound) {
			p.DependsOn = slices.Delete(p.DependsOn, i, i+1)
		} else if err != nil {
			return err
		} else {
			p.DependsOn[i].Reviewed = base
		}
		return nil
	})
}

func (s *Space) mergeText(ctx context.Context) page.MergeText {
	return func(ours, base, theirs string) (string, int, error) {
		out, n, err := s.Repo.MergeFile(ctx, []byte(ours), []byte(base), []byte(theirs))
		return string(out), n, err
	}
}

// recompute sets dependency states and freshness of p from the index.
func (s *Space) recompute(ctx context.Context, db store.DB, p *page.Page) error {
	for i := range p.DependsOn {
		st, err := s.depState(ctx, db, p.DependsOn[i])
		if err != nil {
			return err
		}
		p.DependsOn[i].State = st
	}
	p.Freshness = p.ComputedFreshness()
	return nil
}

func (s *Space) depState(ctx context.Context, db store.DB, d page.Dependency) (string, error) {
	target, err := store.GetPage(ctx, db, s.ID, d.ID)
	if err != nil {
		return "", err
	}
	if target == nil {
		return page.StateDeleted, nil
	}
	if d.Reviewed == "" {
		return page.StateChanged, nil
	}
	h, err := s.hashAt(ctx, db, d.ID, d.Reviewed)
	if err != nil {
		return "", err
	}
	if h != target.ContentHash {
		return page.StateChanged, nil
	}
	return page.StateOK, nil
}

// hashAt returns the content hash of page id at commit, "" if it did not exist.
func (s *Space) hashAt(ctx context.Context, db store.DB, id, commit string) (string, error) {
	if h, ok, err := store.HashAt(ctx, db, s.ID, id, commit); err != nil || ok {
		return h, err
	}
	h := ""
	paths, err := s.Repo.GrepFiles(ctx, commit, id)
	if err != nil {
		s.log().Warn("reviewed commit is not readable", "page", id, "commit", commit, "err", err)
		return "", nil
	}
	for _, path := range paths {
		if p, ok := s.readPage(ctx, commit, path); ok && p.ID == id {
			if h, err = p.ContentHash(); err != nil {
				return "", err
			}
			break
		}
	}
	return h, store.PutHashAt(ctx, db, s.ID, id, commit, h)
}

func clone(p *page.Page) *page.Page {
	q := *p
	q.Answers = slices.Clone(p.Answers)
	q.DependsOn = slices.Clone(p.DependsOn)
	return &q
}
