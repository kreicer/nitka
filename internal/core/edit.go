package core

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"nitka/internal/page"
	"nitka/internal/render"
)

// Edit is what the web editor sends: the fields a user may change.
type Edit struct {
	Title     string   `json:"title"`
	Icon      string   `json:"icon"`
	Domain    string   `json:"domain"`
	Summary   string   `json:"summary"`
	Answers   []string `json:"answers"`
	DependsOn []string `json:"depends_on"`
	Body      string   `json:"body"`
}

var ErrInvalid = errors.New("core: invalid edit")

// iconRe matches set:name; only Phosphor (ph) is shipped for now.
var iconRe = regexp.MustCompile(`^ph:[a-z0-9]+(-[a-z0-9]+)*$`)

// Apply builds the edited page from base. Kept dependencies keep their review;
// new ones are reviewed at the latest processed commit: the user picks a
// related page as it is now, even when the edit itself started from an old
// draft. Id and author cannot change here.
func (s *Space) Apply(ctx context.Context, base *page.Page, e *Edit) (*page.Page, error) {
	title := strings.TrimSpace(e.Title)
	if title == "" {
		return nil, fmt.Errorf("%w: title cannot be empty", ErrInvalid)
	}
	icon := strings.TrimSpace(e.Icon)
	if icon != "" && !iconRe.MatchString(icon) {
		return nil, fmt.Errorf("%w: unknown icon %q", ErrInvalid, icon)
	}
	p := clone(base)
	p.Title = title
	p.Icon = icon
	p.Domain = strings.TrimSpace(e.Domain)
	p.Summary = strings.TrimSpace(e.Summary)
	p.Answers = nil
	for _, a := range e.Answers {
		if a = strings.TrimSpace(a); a != "" {
			p.Answers = append(p.Answers, a)
		}
	}
	p.Body = e.Body
	p.DependsOn = nil
	for _, id := range e.DependsOn {
		if id == p.ID || slices.ContainsFunc(p.DependsOn, func(d page.Dependency) bool { return d.ID == id }) {
			continue
		}
		if i := slices.IndexFunc(base.DependsOn, func(d page.Dependency) bool { return d.ID == id }); i >= 0 {
			p.DependsOn = append(p.DependsOn, base.DependsOn[i])
			continue
		}
		reviewed, err := s.addedAt(ctx, id)
		if err != nil {
			return nil, err
		}
		p.DependsOn = append(p.DependsOn, page.Dependency{ID: id, Reviewed: reviewed})
	}
	return p, nil
}

// addedAt returns the commit a newly added dependency is reviewed at.
func (s *Space) addedAt(ctx context.Context, id string) (string, error) {
	head, err := s.processed(ctx)
	if err != nil {
		return "", err
	}
	if _, _, err := s.Find(ctx, head, id); err != nil {
		if errors.Is(err, ErrNotFound) {
			return "", fmt.Errorf("%w: related page %s not found", ErrInvalid, id)
		}
		return "", err
	}
	return head, nil
}

// SaveEdit applies a web edit made on top of baseCommit.
func (s *Space) SaveEdit(ctx context.Context, user, id, baseCommit string, e *Edit) (string, error) {
	if err := s.Process(ctx); err != nil {
		return "", err
	}
	base, _, err := s.Find(ctx, baseCommit, id)
	if err != nil {
		return "", err
	}
	ours, err := s.Apply(ctx, base, e)
	if err != nil {
		return "", err
	}
	return s.save(ctx, user, baseCommit, base, ours, "Edited page \""+ours.Title+"\"")
}

// Source returns the editable form of a page at the last processed commit.
func (s *Space) Source(ctx context.Context, id string) (*Edit, string, error) {
	commit, err := s.processed(ctx)
	if err != nil {
		return nil, "", err
	}
	p, _, err := s.Find(ctx, commit, id)
	if err != nil {
		return nil, "", err
	}
	return EditOf(p), commit, nil
}

// SourceAt returns the editable form of a page at a commit.
func (s *Space) SourceAt(ctx context.Context, id, commit string) (*Edit, error) {
	p, _, err := s.Find(ctx, commit, id)
	if err != nil {
		return nil, err
	}
	return EditOf(p), nil
}

func EditOf(p *page.Page) *Edit {
	e := &Edit{Title: p.Title, Icon: p.Icon, Domain: p.Domain, Summary: p.Summary, Answers: nonNil(p.Answers), Body: p.Body, DependsOn: []string{}}
	for _, d := range p.DependsOn {
		e.DependsOn = append(e.DependsOn, d.ID)
	}
	return e
}

type Commit struct {
	Hash      string `json:"hash"`
	Author    string `json:"author"`
	Time      int64  `json:"time"`
	Subject   string `json:"subject"`
	Technical bool   `json:"technical"`
	// Agent names the key of the AI agent that made the edit for the author.
	Agent string `json:"agent,omitempty"`
}

// History lists commits that touched a page, newest first, following renames.
func (s *Space) History(ctx context.Context, id string) ([]Commit, error) {
	commit, err := s.processed(ctx)
	if err != nil {
		return nil, err
	}
	_, path, err := s.Find(ctx, commit, id)
	if err != nil {
		return nil, err
	}
	entries, err := s.Repo.PathLog(ctx, commit, path)
	if err != nil {
		return nil, err
	}
	var res []Commit
	for _, e := range entries {
		// --follow guesses renames by similarity, and small pages look alike:
		// past the creation of this page it walks into other pages.
		if _, _, err := s.Find(ctx, e.Hash, id); errors.Is(err, ErrNotFound) {
			break
		} else if err != nil {
			return nil, err
		}
		res = append(res, Commit{Hash: e.Hash, Author: e.Author, Time: e.Time, Subject: e.Subject, Technical: strings.HasPrefix(e.Subject, TechPrefix), Agent: e.Agent})
	}
	return res, nil
}

type Change struct {
	Commit      string `json:"commit"`
	TitleBefore string `json:"title_before"`
	TitleAfter  string `json:"title_after"`
	DiffHTML    string `json:"diff_html"`
	// Fields lists what else changed: icon, domain, related pages and so on.
	Fields []string `json:"fields"`
}

// ChangeAt shows what a commit changed in the text of a page.
func (s *Space) ChangeAt(ctx context.Context, id, commit string) (*Change, error) {
	after, _, err := s.Find(ctx, commit, id)
	if err != nil {
		return nil, err
	}
	c := &Change{Commit: commit, TitleAfter: after.Title}
	var oldText string
	if parent, err := s.Repo.Parent(ctx, commit); err == nil && parent != "" {
		if before, _, err := s.Find(ctx, parent, id); err == nil {
			c.TitleBefore = before.Title
			oldText = render.Text(before.Body)
			c.Fields = changedFields(before, after)
		}
	}
	if c.Fields == nil {
		c.Fields = []string{}
	}
	c.DiffHTML = render.TextDiff(oldText, render.Text(after.Body))
	return c, nil
}

// changedFields names the metadata a person changed between two versions.
func changedFields(a, b *page.Page) []string {
	var f []string
	if a.Icon != b.Icon {
		f = append(f, "icon")
	}
	if a.Domain != b.Domain {
		f = append(f, "domain")
	}
	if a.Author != b.Author {
		f = append(f, "author")
	}
	if a.Summary != b.Summary {
		f = append(f, "summary")
	}
	if !slices.Equal(a.Answers, b.Answers) {
		f = append(f, "answers")
	}
	ids := func(p *page.Page) []string {
		var r []string
		for _, d := range p.DependsOn {
			r = append(r, d.ID)
		}
		slices.Sort(r)
		return r
	}
	if !slices.Equal(ids(a), ids(b)) {
		f = append(f, "related pages")
	} else {
		for _, d := range b.DependsOn {
			i := slices.IndexFunc(a.DependsOn, func(x page.Dependency) bool { return x.ID == d.ID })
			if a.DependsOn[i].Reviewed != d.Reviewed {
				f = append(f, "checked against related pages")
				break
			}
		}
	}
	if a.Freshness != b.Freshness {
		f = append(f, "freshness mark")
	}
	return f
}
