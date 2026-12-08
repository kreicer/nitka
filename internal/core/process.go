package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"nitka/internal/files"
	"nitka/internal/gitrepo"
	"nitka/internal/page"
	"nitka/internal/render"
	"nitka/internal/store"
)

// Process brings the index up to the branch head and writes freshness marks of
// affected pages in one technical commit. It is idempotent: marks are a pure
// function of the tree, so rerunning after a crash at any point recomputes the
// same result and commits nothing twice.
func (s *Space) Process(ctx context.Context) error {
	for {
		err := s.Store.Tx(ctx, func(db store.DB) error { return s.processOnce(ctx, db) })
		if errors.Is(err, errRetry) {
			continue
		}
		return err
	}
}

// Rebuild drops the index and rebuilds it from the head commit.
func (s *Space) Rebuild(ctx context.Context) error {
	err := s.Store.Tx(ctx, func(db store.DB) error {
		if _, err := store.LastProcessed(ctx, db, s.ID); err != nil {
			return err
		}
		return store.SetLastProcessed(ctx, db, s.ID, "")
	})
	if err != nil {
		return err
	}
	return s.Process(ctx)
}

func (s *Space) processOnce(ctx context.Context, db store.DB) error {
	last, err := store.LastProcessed(ctx, db, s.ID)
	if err != nil {
		return err
	}
	if last != "" {
		ok, err := s.Repo.HasCommit(ctx, last)
		if err != nil {
			return err
		}
		if !ok {
			// The repository was replaced: the index describes a history it no
			// longer has, so start over from its head.
			s.log().Warn("last processed commit is not in the repository, rebuilding index", "commit", last)
			if err := store.ClearIndex(ctx, db, s.ID); err != nil {
				return err
			}
			if err := store.SetLastProcessed(ctx, db, s.ID, ""); err != nil {
				return err
			}
			last = ""
		}
	}
	head, err := s.Repo.Head(ctx)
	if err != nil {
		return err
	}
	if last == head {
		return nil
	}

	touched, contentChanged, err := s.reindex(ctx, db, last, head)
	if err != nil {
		return err
	}
	dependents, err := store.Dependents(ctx, db, s.ID, contentChanged)
	if err != nil {
		return err
	}
	affected := append(touched, dependents...)
	slices.Sort(affected)
	affected = slices.Compact(affected)

	var changes []gitrepo.Change
	var marked []*page.Page
	for _, id := range affected {
		ip, err := store.GetPage(ctx, db, s.ID, id)
		if err != nil {
			return err
		}
		if ip == nil {
			continue
		}
		data, ok, err := s.Repo.ReadFile(ctx, head, ip.Path)
		if err != nil || !ok {
			return fmt.Errorf("read %s: %v", ip.Path, err)
		}
		p, err := page.Parse(data)
		if err != nil {
			return err
		}
		if err := s.recompute(ctx, db, p); err != nil {
			return err
		}
		out := p.Format()
		if bytes.Equal(out, data) {
			continue
		}
		changes = append(changes, gitrepo.Change{Path: ip.Path, Content: out})
		marked = append(marked, p)
		ip.Freshness = p.Freshness
		ip.DependsOn = p.DependsOn
		if err := store.UpsertPage(ctx, db, s.ID, ip); err != nil {
			return err
		}
	}

	if len(changes) == 0 {
		return store.SetLastProcessed(ctx, db, s.ID, head)
	}
	tech, err := s.Repo.Commit(ctx, head, changes, s.System, techMessage(marked))
	if errors.Is(err, gitrepo.ErrRefMoved) {
		return errRetry
	}
	if err != nil {
		return err
	}
	if s.AfterTechCommit != nil {
		if err := s.AfterTechCommit(); err != nil {
			return err
		}
	}
	return store.SetLastProcessed(ctx, db, s.ID, tech)
}

func techMessage(ps []*page.Page) string {
	var b strings.Builder
	b.WriteString(TechPrefix + "freshness\n\n")
	for _, p := range ps {
		fmt.Fprintf(&b, "%s %s %s\n", p.ID, p.Freshness, p.Title)
	}
	return b.String()
}

// reindex updates the index from last to head. touched are pages whose files
// changed; contentChanged are pages whose content hash or status changed, which
// appeared or which disappeared.
func (s *Space) reindex(ctx context.Context, db store.DB, last, head string) (touched, contentChanged []string, err error) {
	if last == "" {
		if err := store.ClearIndex(ctx, db, s.ID); err != nil {
			return nil, nil, err
		}
	}
	diff, err := s.Repo.Diff(ctx, last, head)
	if err != nil {
		return nil, nil, err
	}

	old := map[string]*store.Page{}
	freed := map[string]bool{}
	type found struct {
		page *page.Page
		path string
	}
	var added []found
	addedIDs := map[string]bool{}

	for _, f := range diff {
		if f.Status != 'A' {
			ip, err := store.PageByPath(ctx, db, s.ID, f.Path)
			if err != nil {
				return nil, nil, err
			}
			if ip != nil {
				old[ip.ID] = ip
				freed[f.Path] = true
			}
		}
		if f.Status == 'D' || !strings.HasSuffix(f.Path, ".md") {
			continue
		}
		data, _, err := s.Repo.ReadFile(ctx, head, f.Path)
		if err != nil {
			return nil, nil, err
		}
		p, err := page.Parse(data)
		if errors.Is(err, page.ErrNoFrontmatter) {
			continue // README.md, AGENTS.md and other plain files
		}
		if err != nil || p.ID == "" {
			s.log().Warn("file is not a page", "path", f.Path, "err", err)
			continue
		}
		if addedIDs[p.ID] {
			s.log().Warn("duplicate page id", "id", p.ID, "path", f.Path)
			continue
		}
		addedIDs[p.ID] = true
		added = append(added, found{p, f.Path})
	}

	for id := range old {
		if err := store.DeletePage(ctx, db, s.ID, id); err != nil {
			return nil, nil, err
		}
	}
	for _, a := range added {
		prev := old[a.page.ID]
		if prev == nil {
			existing, err := store.GetPage(ctx, db, s.ID, a.page.ID)
			if err != nil {
				return nil, nil, err
			}
			if existing != nil && !freed[existing.Path] {
				s.log().Warn("duplicate page id", "id", a.page.ID, "path", a.path, "existing", existing.Path)
				continue
			}
			prev = existing
		}
		hash, err := a.page.ContentHash()
		if err != nil {
			return nil, nil, err
		}
		if prev == nil || prev.ContentHash != hash {
			contentChanged = append(contentChanged, a.page.ID)
		}
		touched = append(touched, a.page.ID)
		if err := store.UpsertPage(ctx, db, s.ID, &store.Page{
			ID: a.page.ID, Path: a.path, Title: a.page.Title, Icon: a.page.Icon, Author: a.page.Author,
			Domain: a.page.Domain, Freshness: a.page.Freshness, Summary: a.page.Summary,
			Answers: a.page.Answers, ContentHash: hash, IsStub: a.page.IsStub(),
			BodyText: render.Text(a.page.Body), DependsOn: a.page.DependsOn,
		}); err != nil {
			return nil, nil, err
		}
		if err := store.SetFileRefs(ctx, db, s.ID, a.page.ID, files.Refs(a.page.Body)); err != nil {
			return nil, nil, err
		}
	}
	for id := range old {
		if !slices.Contains(touched, id) {
			contentChanged = append(contentChanged, id)
		}
	}
	return touched, contentChanged, nil
}
