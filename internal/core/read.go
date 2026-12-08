package core

import (
	"context"
	"html"
	"strings"
	"time"

	"nitka/internal/page"
	"nitka/internal/render"
	"nitka/internal/store"
)

type PageRef struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Icon      string `json:"icon"`
	Author    string `json:"author"`
	Domain    string `json:"domain"`
	Freshness string `json:"freshness"`
	IsStub    bool   `json:"is_stub"`
	// Draft means the page has unpublished changes; only List fills it.
	Draft bool `json:"draft,omitempty"`
	// Deps holds dependency ids; only List fills it.
	Deps []string `json:"deps,omitempty"`
}

type DepView struct {
	PageRef
	Exists   bool   `json:"exists"`
	State    string `json:"state"`
	Reviewed string `json:"reviewed"`
}

type PageView struct {
	ID         string           `json:"id"`
	Title      string           `json:"title"`
	Icon       string           `json:"icon"`
	Author     string           `json:"author"`
	Domain     string           `json:"domain"`
	Freshness  string           `json:"freshness"`
	Summary    string           `json:"summary"`
	Answers    []string         `json:"answers"`
	Path       string           `json:"path"`
	IsStub     bool             `json:"is_stub"`
	HTML       string           `json:"html"`
	TOC        []render.Heading `json:"toc"`
	DependsOn  []DepView        `json:"depends_on"`
	Dependents []PageRef        `json:"dependents"`
	Commit     string           `json:"commit"`
	// Draft is set while the page has unpublished changes.
	Draft *DraftInfo `json:"draft"`
}

type DraftInfo struct {
	User      string    `json:"user"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Reason struct {
	Dep      PageRef `json:"dep"`
	State    string  `json:"state"`
	Reviewed string  `json:"reviewed"`
	// DiffHTML is the dependency text with changes since the review marked,
	// or, for a deleted dependency, the text it had when it was last reviewed.
	DiffHTML string `json:"diff_html"`
}

func ref(p *store.Page) PageRef {
	return PageRef{ID: p.ID, Title: p.Title, Icon: p.Icon, Author: p.Author, Domain: p.Domain, Freshness: p.Freshness, IsStub: p.IsStub}
}

func (s *Space) List(ctx context.Context, onlyOutdated bool) ([]PageRef, error) {
	ps, err := store.ListPages(ctx, s.Store.DB(), s.ID, onlyOutdated)
	if err != nil {
		return nil, err
	}
	links, err := store.Links(ctx, s.Store.DB(), s.ID)
	if err != nil {
		return nil, err
	}
	drafts, err := store.DraftEditors(ctx, s.Store.DB(), s.ID)
	if err != nil {
		return nil, err
	}
	res := make([]PageRef, len(ps))
	for i, p := range ps {
		res[i] = ref(p)
		res[i].Deps = links[p.ID]
		_, res[i].Draft = drafts[p.ID]
	}
	return res, nil
}

// View returns a page as of the last processed commit.
func (s *Space) View(ctx context.Context, id string) (*PageView, error) {
	db := s.Store.DB()
	ip, err := store.GetPage(ctx, db, s.ID, id)
	if err != nil {
		return nil, err
	}
	if ip == nil {
		return nil, ErrNotFound
	}
	commit, err := s.processed(ctx)
	if err != nil {
		return nil, err
	}
	data, ok, err := s.Repo.ReadFile(ctx, commit, ip.Path)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNotFound
	}
	p, err := page.Parse(data)
	if err != nil {
		return nil, err
	}
	r, err := render.Page(p.Body)
	if err != nil {
		return nil, err
	}
	v := &PageView{
		ID: p.ID, Title: p.Title, Icon: p.Icon, Author: p.Author, Domain: p.Domain, Freshness: p.Freshness,
		Summary: p.Summary, Answers: nonNil(p.Answers), Path: ip.Path, IsStub: p.IsStub(),
		HTML: r.HTML, TOC: r.TOC, DependsOn: []DepView{}, Dependents: []PageRef{}, Commit: commit,
	}
	if d, err := store.GetDraft(ctx, db, s.ID, id); err != nil {
		return nil, err
	} else if d != nil {
		v.Draft = &DraftInfo{User: d.User, UpdatedAt: d.UpdatedAt}
	}
	for _, d := range p.DependsOn {
		dv := DepView{PageRef: PageRef{ID: d.ID}, State: d.State, Reviewed: d.Reviewed}
		if t, err := store.GetPage(ctx, db, s.ID, d.ID); err != nil {
			return nil, err
		} else if t != nil {
			dv.PageRef, dv.Exists = ref(t), true
		}
		v.DependsOn = append(v.DependsOn, dv)
	}
	ids, err := store.Dependents(ctx, db, s.ID, []string{id})
	if err != nil {
		return nil, err
	}
	for _, did := range ids {
		if t, err := store.GetPage(ctx, db, s.ID, did); err != nil {
			return nil, err
		} else if t != nil {
			v.Dependents = append(v.Dependents, ref(t))
		}
	}
	return v, nil
}

// Reasons explains why a page is possibly outdated, per dependency.
func (s *Space) Reasons(ctx context.Context, id string) ([]Reason, error) {
	v, err := s.View(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.reasons(ctx, v, false)
}

// reasons fills DiffHTML, or plain text with [-removed-] and {+added+} parts.
func (s *Space) reasons(ctx context.Context, v *PageView, plain bool) ([]Reason, error) {
	res := []Reason{}
	for _, d := range v.DependsOn {
		if d.State == page.StateOK {
			continue
		}
		r := Reason{Dep: d.PageRef, State: d.State, Reviewed: d.Reviewed}
		var oldText string
		if d.Reviewed != "" {
			if old, _, err := s.Find(ctx, d.Reviewed, d.ID); err == nil {
				oldText = render.Text(old.Body)
				if r.Dep.Title == "" {
					r.Dep.Title = old.Title
				}
			}
		}
		if d.Exists {
			cur, _, err := s.Find(ctx, v.Commit, d.ID)
			if err != nil {
				return nil, err
			}
			if plain {
				r.DiffHTML = render.PlainDiff(oldText, render.Text(cur.Body))
			} else {
				r.DiffHTML = render.TextDiff(oldText, render.Text(cur.Body))
			}
		} else if plain {
			r.DiffHTML = oldText
		} else {
			r.DiffHTML = strings.ReplaceAll(html.EscapeString(oldText), "\n", "<br>")
		}
		res = append(res, r)
	}
	return res, nil
}

func (s *Space) Search(ctx context.Context, q, domain string) ([]store.SearchHit, error) {
	return store.Search(ctx, s.Store.DB(), s.ID, q, domain, 20)
}

func (s *Space) processed(ctx context.Context) (string, error) {
	return store.Processed(ctx, s.Store.DB(), s.ID)
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
