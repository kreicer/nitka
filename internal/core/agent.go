package core

import (
	"context"
	"fmt"
	"strings"

	"nitka/internal/page"
	"nitka/internal/store"
)

// AgentDep is a dependency as an agent sees it.
type AgentDep struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	State     string `json:"state" jsonschema:"ok, changed (text changed since the last check) or deleted"`
	Freshness string `json:"freshness,omitempty" jsonschema:"freshness of the dependency itself"`
	Changes   string `json:"changes,omitempty" jsonschema:"for changed: the text with [-removed-] and {+added+} parts since the last check; for deleted: its last checked text"`
}

// AgentPage is a page with everything an agent needs to decide whether to
// rely on it.
type AgentPage struct {
	ID           string     `json:"id"`
	Version      string     `json:"version" jsonschema:"pass it to update_page"`
	Title        string     `json:"title"`
	Domain       string     `json:"domain"`
	Author       string     `json:"author"`
	Freshness    string     `json:"freshness" jsonschema:"current or possibly_outdated"`
	Summary      string     `json:"summary,omitempty"`
	Answers      []string   `json:"answers,omitempty"`
	Text         string     `json:"text" jsonschema:"page text in Markdown; links to other pages look like [text](/p/<id>)"`
	Dependencies []AgentDep `json:"dependencies,omitempty"`
	Warnings     []string   `json:"warnings,omitempty" jsonschema:"tell the user about these when your answer relies on this page"`
}

// maxChain bounds how far AgentView looks for outdated pages up the chain.
const maxChain = 10

// AgentView returns a page with dependency states, what changed in them and
// warnings, including outdated pages further up the chain.
func (s *Space) AgentView(ctx context.Context, id string) (*AgentPage, error) {
	v, err := s.View(ctx, id)
	if err != nil {
		return nil, err
	}
	p, _, err := s.Find(ctx, v.Commit, id)
	if err != nil {
		return nil, err
	}
	res := &AgentPage{
		ID: v.ID, Version: v.Commit, Title: v.Title, Domain: v.Domain, Author: v.Author, Freshness: v.Freshness,
		Summary: v.Summary, Answers: v.Answers, Text: p.Body,
	}
	reasons, err := s.reasons(ctx, v, true)
	if err != nil {
		return nil, err
	}
	changes := map[string]string{}
	for _, r := range reasons {
		changes[r.Dep.ID] = r.DiffHTML
	}
	var changed []string
	for _, d := range v.DependsOn {
		ad := AgentDep{ID: d.ID, Title: d.Title, State: d.State, Changes: changes[d.ID]}
		if d.Exists {
			ad.Freshness = d.Freshness
		}
		if ad.Title == "" {
			ad.Title = d.ID
		}
		if d.State != page.StateOK {
			changed = append(changed, fmt.Sprintf("%q (%s)", ad.Title, d.State))
		}
		res.Dependencies = append(res.Dependencies, ad)
	}

	if len(changed) > 0 {
		res.Warnings = append(res.Warnings, "This page may be out of date: pages it relies on changed since it was last checked: "+
			strings.Join(changed, ", ")+". See `changes` of those dependencies.")
	}
	chain, err := s.chainWarnings(ctx, v)
	if err != nil {
		return nil, err
	}
	res.Warnings = append(res.Warnings, chain...)
	return res, nil
}

// chainWarnings walks dependencies of dependencies and reports pages that are
// possibly outdated: marks do not cascade, so a current page
// may rest on an outdated one.
func (s *Space) chainWarnings(ctx context.Context, v *PageView) ([]string, error) {
	type step struct{ id, via string }
	seen := map[string]bool{v.ID: true}
	var queue []step
	for _, d := range v.DependsOn {
		if d.Exists && !seen[d.ID] {
			seen[d.ID] = true
			queue = append(queue, step{d.ID, ""})
		}
	}
	var res []string
	for depth := 0; len(queue) > 0 && depth < maxChain; depth++ {
		var next []step
		for _, st := range queue {
			ip, err := store.GetPage(ctx, s.Store.DB(), s.ID, st.id)
			if err != nil {
				return nil, err
			}
			if ip == nil {
				continue
			}
			via := ""
			if st.via != "" {
				via = fmt.Sprintf(" (through %q)", st.via)
			}
			if ip.Freshness == page.PossiblyOutdated {
				res = append(res, fmt.Sprintf("It relies on %q%s, which is itself possibly out of date.", ip.Title, via))
			}
			for _, d := range ip.DependsOn {
				if !seen[d.ID] {
					seen[d.ID] = true
					next = append(next, step{d.ID, ip.Title})
				}
			}
		}
		queue = next
	}
	return res, nil
}

// AgentOutdated lists possibly outdated pages with the dependencies that changed.
type AgentOutdated struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Domain  string   `json:"domain"`
	Changed []string `json:"changed" jsonschema:"titles of dependencies that changed or were deleted"`
}

func (s *Space) AgentOutdatedList(ctx context.Context) ([]AgentOutdated, error) {
	db := s.Store.DB()
	ps, err := store.ListPages(ctx, db, s.ID, true)
	if err != nil {
		return nil, err
	}
	res := []AgentOutdated{}
	for _, p := range ps {
		o := AgentOutdated{ID: p.ID, Title: p.Title, Domain: p.Domain, Changed: []string{}}
		for _, d := range p.DependsOn {
			if d.State == page.StateOK {
				continue
			}
			title := d.ID
			if t, err := store.GetPage(ctx, db, s.ID, d.ID); err != nil {
				return nil, err
			} else if t != nil {
				title = t.Title
			}
			o.Changed = append(o.Changed, title+" ("+d.State+")")
		}
		res = append(res, o)
	}
	return res, nil
}
