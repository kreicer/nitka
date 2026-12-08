package core

import (
	"context"
	"errors"
	"strings"

	"nitka/internal/files"
	"nitka/internal/gitrepo"
)

// UnlinkFile takes file id out of every page that shows or links to it, in one commit.
func (s *Space) UnlinkFile(ctx context.Context, user, id, name string) error {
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
			p, path, err := s.Find(ctx, head, r.ID)
			if err != nil {
				return err
			}
			if !strings.Contains(p.Body, "/files/"+id) {
				continue
			}
			p.Body = files.Unlink(p.Body, id)
			changes = append(changes, gitrepo.Change{Path: path, Content: p.Format()})
		}
		if len(changes) == 0 {
			return nil
		}
		_, err = s.Repo.Commit(ctx, head, changes, UserIdentity(user), "Deleted file \""+name+"\"")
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
