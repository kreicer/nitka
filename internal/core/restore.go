package core

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"nitka/internal/files"
	"nitka/internal/page"
	"nitka/internal/store"
)

var blankLines = regexp.MustCompile(`\n{3,}`)

// RestorePlan is what restoring a version of a page brings back and what it
// cannot: files deleted since and related pages that no longer exist.
type RestorePlan struct {
	Commit       string `json:"commit"`
	Author       string `json:"author"`
	Time         int64  `json:"time"`
	MissingFiles int    `json:"missing_files"`
	MissingPages int    `json:"missing_pages"`

	version *page.Page
	base    *page.Page
	head    string
}

// PlanRestore prepares bringing back the version of page id made by commit.
// Only versions made by people can be restored.
func (s *Space) PlanRestore(ctx context.Context, id, commit string) (*RestorePlan, error) {
	if err := s.Process(ctx); err != nil {
		return nil, err
	}
	hist, err := s.History(ctx, id)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(hist, func(c Commit) bool { return c.Hash == commit })
	if i < 0 || hist[i].Technical {
		return nil, fmt.Errorf("%w: no such version of the page", ErrInvalid)
	}
	head, err := s.processed(ctx)
	if err != nil {
		return nil, err
	}
	base, _, err := s.Find(ctx, head, id)
	if err != nil {
		return nil, err
	}
	old, _, err := s.Find(ctx, commit, id)
	if err != nil {
		return nil, err
	}
	p := clone(base)
	p.Title, p.Icon, p.Domain, p.Summary, p.Answers = old.Title, old.Icon, old.Domain, old.Summary, old.Answers
	plan := &RestorePlan{Commit: commit, Author: hist[i].Author, Time: hist[i].Time, version: p, base: base, head: head}

	// Related pages come back as they were checked then, so the page may turn
	// out outdated against what they say now.
	p.DependsOn = nil
	for _, d := range old.DependsOn {
		if _, _, err := s.Find(ctx, head, d.ID); errors.Is(err, ErrNotFound) {
			plan.MissingPages++
			continue
		} else if err != nil {
			return nil, err
		}
		p.DependsOn = append(p.DependsOn, d)
	}

	p.Body = old.Body
	refs := files.Refs(old.Body)
	if len(refs) == 0 {
		return plan, nil
	}
	have, err := store.ListFiles(ctx, s.Store.DB(), s.ID, refs)
	if err != nil {
		return nil, err
	}
	for _, f := range refs {
		if !slices.ContainsFunc(have, func(h *store.File) bool { return h.ID == f }) {
			p.Body = files.Unlink(p.Body, f)
			plan.MissingFiles++
		}
	}
	if plan.MissingFiles > 0 {
		p.Body = strings.TrimRight(blankLines.ReplaceAllString(p.Body, "\n\n"), "\n") + "\n"
	}
	return plan, nil
}

// Restore makes the planned version the current one with a new commit. The
// author and id of the page stay as they are now.
func (s *Space) Restore(ctx context.Context, user string, plan *RestorePlan) (string, error) {
	when := time.Unix(plan.Time, 0).UTC().Format("2006-01-02")
	msg := fmt.Sprintf("Restored page %q to the version by %s of %s", plan.version.Title, plan.Author, when)
	return s.save(ctx, user, plan.head, plan.base, plan.version, msg)
}
