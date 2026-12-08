package core

import (
	"context"
	"errors"

	"nitka/internal/gitrepo"
	"nitka/internal/page"
)

// SetAuthor makes login the author of a page. Who may do it is checked by the caller.
func (s *Space) SetAuthor(ctx context.Context, user, id, login string) error {
	return s.Update(ctx, user, id, "Transferred authorship to "+login, func(_ string, p *page.Page) error {
		p.Author = login
		return nil
	})
}

// TransferPages makes to the author of every page of from in one commit.
func (s *Space) TransferPages(ctx context.Context, user, from, to, msg string) error {
	for {
		if err := s.Process(ctx); err != nil {
			return err
		}
		refs, err := s.List(ctx, false)
		if err != nil {
			return err
		}
		head, err := s.Repo.Head(ctx)
		if err != nil {
			return err
		}
		var changes []gitrepo.Change
		for _, r := range refs {
			if r.Author != from {
				continue
			}
			p, path, err := s.Find(ctx, head, r.ID)
			if err != nil {
				return err
			}
			if p.Author != from {
				continue
			}
			p.Author = to
			changes = append(changes, gitrepo.Change{Path: path, Content: p.Format()})
		}
		if len(changes) == 0 {
			return nil
		}
		_, err = s.Repo.Commit(ctx, head, changes, UserIdentity(user), msg)
		if errors.Is(err, gitrepo.ErrRefMoved) {
			continue
		}
		if err != nil {
			return err
		}
		return s.Process(ctx)
	}
}
