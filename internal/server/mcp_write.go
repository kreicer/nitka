package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitka/internal/core"
	"nitka/internal/files"
	"nitka/internal/store"
)

// maxAgentFile is the largest file an agent may attach in a tool call.
const maxAgentFile = 1 << 20

var (
	errBrowserDraft = errors.New("people are editing the draft of this page in the browser; " +
		"you cannot change, publish or discard it. Publish your change right away with publish: true, or ask them")
	errNoDraft = errors.New("the page has no draft")
)

// pageFields are the fields an agent may set; omitted ones stay as they are.
type pageFields struct {
	Title     *string   `json:"title,omitempty"`
	Icon      *string   `json:"icon,omitempty" jsonschema:"Phosphor icon as ph:<name>, e.g. ph:rocket; empty to remove"`
	Domain    *string   `json:"domain,omitempty" jsonschema:"topic of the page; see list_domains"`
	Summary   *string   `json:"summary,omitempty" jsonschema:"1-2 sentences: what the page says, in the page language"`
	Answers   *[]string `json:"answers,omitempty" jsonschema:"questions this page answers, in the page language"`
	DependsOn *[]string `json:"depends_on,omitempty" jsonschema:"ids of pages this page relies on: when they change, this page is marked possibly outdated"`
	Text      *string   `json:"text,omitempty" jsonschema:"the whole page text in Markdown; link pages as [text](/p/<id>)"`
}

func (f *pageFields) applyTo(e *core.Edit) {
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = *v
		}
	}
	set(&e.Title, f.Title)
	set(&e.Icon, f.Icon)
	set(&e.Domain, f.Domain)
	set(&e.Summary, f.Summary)
	set(&e.Body, f.Text)
	if f.Answers != nil {
		e.Answers = *f.Answers
	}
	if f.DependsOn != nil {
		e.DependsOn = *f.DependsOn
	}
}

type createIn struct {
	Title     string   `json:"title"`
	Icon      string   `json:"icon,omitempty" jsonschema:"Phosphor icon as ph:<name>, e.g. ph:rocket"`
	Domain    string   `json:"domain,omitempty" jsonschema:"topic of the page; see list_domains"`
	Summary   string   `json:"summary,omitempty" jsonschema:"1-2 sentences: what the page says, in the page language"`
	Answers   []string `json:"answers,omitempty" jsonschema:"questions this page answers, in the page language"`
	DependsOn []string `json:"depends_on,omitempty" jsonschema:"ids of pages this page relies on"`
	Text      string   `json:"text,omitempty" jsonschema:"page text in Markdown; link pages as [text](/p/<id>)"`
	Publish   bool     `json:"publish,omitempty" jsonschema:"true publishes the text right away; by default it stays a draft for people to review"`
}

type stubIn struct {
	Title  string `json:"title"`
	Domain string `json:"domain,omitempty" jsonschema:"topic of the page; see list_domains"`
}

type updateIn struct {
	ID      string `json:"id"`
	Version string `json:"version" jsonschema:"version of the page from read_page; changes made since are merged with yours"`
	pageFields
	Publish bool `json:"publish,omitempty" jsonschema:"true publishes right away; by default the change goes into the draft of the page for people to review"`
}

type writeOut struct {
	ID        string `json:"id"`
	URL       string `json:"url" jsonschema:"the page in the browser, for the user"`
	Published bool   `json:"published" jsonschema:"false: the change is a draft, people see it when they open the page"`
	Version   string `json:"version,omitempty" jsonschema:"the new version of the page, when published"`
	Unchanged bool   `json:"unchanged,omitempty" jsonschema:"the edit changed nothing but Markdown formatting"`
}

type reviewIn struct {
	ID         string `json:"id"`
	Dependency string `json:"dependency" jsonschema:"id of the page it relies on that you checked"`
}

type restoreIn struct {
	ID      string `json:"id"`
	Version string `json:"version" jsonschema:"version from page_history"`
}

type domainOut struct {
	Name  string `json:"name"`
	Pages int    `json:"pages"`
}

type domainsOut struct {
	Domains []domainOut `json:"domains"`
}

type versionOut struct {
	Version   string `json:"version"`
	Author    string `json:"author"`
	Agent     string `json:"agent,omitempty" jsonschema:"the AI agent that made the edit for the author"`
	Date      string `json:"date"`
	What      string `json:"what"`
	Technical bool   `json:"technical,omitempty" jsonschema:"made by the wiki itself, e.g. a freshness mark; cannot be restored"`
}

type historyOut struct {
	Versions []versionOut `json:"versions"`
}

type uploadIn struct {
	Name string `json:"name" jsonschema:"file name with extension, e.g. scheme.png"`
	Data string `json:"data" jsonschema:"the file in base64, at most 1 MB"`
}

type uploadOut struct {
	ID       string `json:"id"`
	Markdown string `json:"markdown" jsonschema:"put this into the page text"`
}

type doneOut struct {
	Done bool `json:"done"`
}

var destructive = &mcp.ToolAnnotations{DestructiveHint: new(true)}

// addWriteTools lets the agent change the wiki as the owner of the key.
// Every commit it makes names the key.
func (s *Server) addWriteTools(srv *mcp.Server, u *store.User, k *store.APIKey, url func(string) string) {
	agent := func(ctx context.Context) context.Context { return core.ViaAgent(ctx, k.Name) }

	mcp.AddTool(srv, &mcp.Tool{
		Name: "create_page",
		Description: "Create a page. By default its text is a draft: the page exists with its title, and people review the text " +
			"and publish it in the browser. Publish right away only when the user asked for it.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in createIn) (*mcp.CallToolResult, writeOut, error) {
		ctx = agent(ctx)
		np := core.NewPage{Title: strings.TrimSpace(in.Title), Domain: strings.TrimSpace(in.Domain)}
		if np.Title == "" {
			return nil, writeOut{}, errors.New("title cannot be empty")
		}
		if in.Publish {
			np.Icon, np.Summary, np.Answers, np.Body, np.DependsOn = strings.TrimSpace(in.Icon), strings.TrimSpace(in.Summary), in.Answers, in.Text, in.DependsOn
		}
		id, err := s.space.Create(ctx, u.Login, np)
		if err != nil {
			return nil, writeOut{}, s.writeError(err)
		}
		if in.Publish {
			return nil, writeOut{ID: id, URL: url(id), Published: true}, nil
		}
		f := pageFields{Icon: &in.Icon, Summary: &in.Summary, Answers: &in.Answers, DependsOn: &in.DependsOn, Text: &in.Text}
		if err := s.writeDraft(ctx, u, id, "", &f); err != nil {
			return nil, writeOut{}, s.writeError(err)
		}
		return nil, writeOut{ID: id, URL: url(id)}, nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name: "create_stub",
		Description: "Create an empty page with a title: a stub that shows a gap in the wiki, something pages rely on but nobody has described yet. " +
			"Other pages can rely on it right away.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in stubIn) (*mcp.CallToolResult, writeOut, error) {
		title := strings.TrimSpace(in.Title)
		if title == "" {
			return nil, writeOut{}, errors.New("title cannot be empty")
		}
		id, err := s.space.Create(agent(ctx), u.Login, core.NewPage{Title: title, Domain: strings.TrimSpace(in.Domain)})
		if err != nil {
			return nil, writeOut{}, s.writeError(err)
		}
		return nil, writeOut{ID: id, URL: url(id), Published: true}, nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name: "update_page",
		Description: "Change a page: pass the version from read_page and only the fields you change; text replaces the whole text. " +
			"By default the change goes into the draft of the page, where people review and publish it; publish right away only when the user asked for it. " +
			"If someone changed the same places since your version, you get an error: read the page again and redo the edit.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in updateIn) (*mcp.CallToolResult, writeOut, error) {
		ctx, id := agent(ctx), strings.TrimSpace(in.ID)
		if !isHex(in.Version) {
			return nil, writeOut{}, errors.New("version is required: take it from read_page")
		}
		if !in.Publish {
			if err := s.writeDraft(ctx, u, id, in.Version, &in.pageFields); err != nil {
				return nil, writeOut{}, s.writeError(err)
			}
			return nil, writeOut{ID: id, URL: url(id)}, nil
		}
		e, err := s.space.SourceAt(ctx, id, in.Version)
		if err != nil {
			return nil, writeOut{}, s.versionError(err)
		}
		in.applyTo(e)
		commit, err := s.space.SaveEdit(ctx, u.Login, id, in.Version, e)
		if err != nil {
			return nil, writeOut{}, s.writeError(err)
		}
		return nil, writeOut{ID: id, URL: url(id), Published: true, Version: commit, Unchanged: commit == ""}, nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "publish_draft",
		Description: "Publish the draft of a page that an agent wrote. Do it only when the user asked to publish.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in readIn) (*mcp.CallToolResult, writeOut, error) {
		ctx, id := agent(ctx), strings.TrimSpace(in.ID)
		d, err := s.agentDraft(ctx, s.store.DB(), id)
		if err != nil {
			return nil, writeOut{}, s.writeError(err)
		}
		e, err := s.draftEdit(ctx, id, d)
		if err != nil {
			return nil, writeOut{}, s.writeError(err)
		}
		commit, err := s.space.SaveEdit(ctx, u.Login, id, d.BaseCommit, e)
		if ce := (*core.ConflictError)(nil); errors.As(err, &ce) {
			return nil, writeOut{}, errors.New("the page was changed in the same places since the draft was made; " +
				"read the page, redo the edit on its version with update_page and publish: true, then discard_draft")
		}
		if err != nil {
			return nil, writeOut{}, s.writeError(err)
		}
		_, head, err := s.space.Source(ctx, id)
		if err != nil {
			return nil, writeOut{}, s.writeError(err)
		}
		if err := s.settleDraft(ctx, id, u.Login, d.Gen, 0, head); err != nil {
			return nil, writeOut{}, s.toolError(err)
		}
		return nil, writeOut{ID: id, URL: url(id), Published: true, Version: commit, Unchanged: commit == ""}, nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "discard_draft",
		Description: "Throw away the draft of a page that an agent wrote; the published page stays as it is.",
		Annotations: destructive,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in readIn) (*mcp.CallToolResult, doneOut, error) {
		id := strings.TrimSpace(in.ID)
		err := s.store.Tx(ctx, func(db store.DB) error {
			if _, err := s.agentDraft(ctx, db, id); err != nil {
				return err
			}
			return store.DeleteDraft(ctx, db, s.space.ID, id)
		})
		if err != nil {
			return nil, doneOut{}, s.writeError(err)
		}
		s.hub.publish(id, 0, map[string]any{"type": "reset", "reason": "discarded", "by": u.Login})
		return nil, doneOut{Done: true}, nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name: "mark_reviewed",
		Description: "Mark that a page is still current with respect to a page it relies on, after you checked what changed there " +
			"(read_page shows it). When no changed dependency is left, the possibly outdated mark goes away.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in reviewIn) (*mcp.CallToolResult, doneOut, error) {
		if err := s.space.Ack(agent(ctx), u.Login, strings.TrimSpace(in.ID), strings.TrimSpace(in.Dependency)); err != nil {
			return nil, doneOut{}, s.writeError(err)
		}
		return nil, doneOut{Done: true}, nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "list_domains",
		Description: "List the domains (topics) of the wiki with the number of pages in each, to put a new page into one of them.",
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, domainsOut, error) {
		ps, err := s.space.List(ctx, false)
		if err != nil {
			return nil, domainsOut{}, s.toolError(err)
		}
		count := map[string]int{}
		for _, p := range ps {
			if p.Domain != "" {
				count[p.Domain]++
			}
		}
		out := domainsOut{Domains: []domainOut{}}
		for name, n := range count {
			out.Domains = append(out.Domains, domainOut{name, n})
		}
		sort.Slice(out.Domains, func(i, j int) bool { return out.Domains[i].Name < out.Domains[j].Name })
		return nil, out, nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "page_history",
		Description: "List the versions of a page, newest first: who made each one and what it was.",
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in readIn) (*mcp.CallToolResult, historyOut, error) {
		cs, err := s.space.History(ctx, strings.TrimSpace(in.ID))
		if err != nil {
			return nil, historyOut{}, s.writeError(err)
		}
		out := historyOut{Versions: []versionOut{}}
		for _, c := range cs {
			out.Versions = append(out.Versions, versionOut{
				Version: c.Hash, Author: c.Author, Agent: c.Agent, What: c.Subject, Technical: c.Technical,
				Date: time.Unix(c.Time, 0).UTC().Format("2006-01-02 15:04"),
			})
		}
		return nil, out, nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name: "restore_version",
		Description: "Bring back an earlier version of a page from page_history as a new version; the history keeps everything. " +
			"Files deleted since and pages that no longer exist do not come back.",
		Annotations: destructive,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in restoreIn) (*mcp.CallToolResult, writeOut, error) {
		ctx, id := agent(ctx), strings.TrimSpace(in.ID)
		if d, err := store.GetDraft(ctx, s.store.DB(), s.space.ID, id); err != nil {
			return nil, writeOut{}, s.toolError(err)
		} else if d != nil {
			return nil, writeOut{}, errors.New("the page has an unpublished draft; it has to be published or discarded first")
		}
		plan, err := s.space.PlanRestore(ctx, id, strings.TrimSpace(in.Version))
		if err != nil {
			return nil, writeOut{}, s.writeError(err)
		}
		commit, err := s.space.Restore(ctx, u.Login, plan)
		if ce := (*core.ConflictError)(nil); errors.As(err, &ce) {
			return nil, writeOut{}, errors.New("the page was changed just now, try again")
		}
		if err != nil {
			return nil, writeOut{}, s.writeError(err)
		}
		return nil, writeOut{ID: id, URL: url(id), Published: true, Version: commit, Unchanged: commit == ""}, nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name: "upload_file",
		Description: "Attach an image or a small file, at most 1 MB, and get the Markdown to put into a page text. " +
			"Allowed types: " + files.Allowed + ".",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in uploadIn) (*mcp.CallToolResult, uploadOut, error) {
		data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(in.Data))
		if err != nil {
			return nil, uploadOut{}, errors.New("data must be the file in base64")
		}
		if len(data) > maxAgentFile {
			return nil, uploadOut{}, errors.New("the file is larger than 1 MB; ask the user to attach it in the browser")
		}
		f, err := s.addFile(ctx, u, in.Name, bytes.NewReader(data))
		var re *rejected
		if errors.As(err, &re) {
			return nil, uploadOut{}, re
		}
		if err != nil {
			return nil, uploadOut{}, s.toolError(err)
		}
		md := fmt.Sprintf("[%s](/files/%s)", f.Name, f.ID)
		if toJSON(f).Image {
			md = "!" + md
		}
		return nil, uploadOut{ID: f.ID, Markdown: md}, nil
	})
}

// agentDraft returns the draft of a page if an agent may handle it: one with
// no log of browser changes. A page made in the browser starts with an empty
// draft, which an agent may fill.
func (s *Server) agentDraft(ctx context.Context, db store.DB, id string) (*store.Draft, error) {
	d, err := store.GetDraft(ctx, db, s.space.ID, id)
	if err != nil {
		return nil, err
	}
	if d == nil {
		return nil, errNoDraft
	}
	if seq, err := store.LastDraftSeq(ctx, db, s.space.ID, id); err != nil {
		return nil, err
	} else if seq > 0 {
		return nil, errBrowserDraft
	}
	return d, nil
}

// draftEdit is the page as a draft without a log has it.
func (s *Server) draftEdit(ctx context.Context, id string, d *store.Draft) (*core.Edit, error) {
	if d.Content == nil {
		return s.space.SourceAt(ctx, id, d.BaseCommit)
	}
	e := &core.Edit{}
	return e, json.Unmarshal(d.Content, e)
}

// writeDraft puts the fields into the draft of a page, starting one on top of
// version (or of the current version when it is "") if there is none.
// Browsers that have the page open reload it to show the draft.
func (s *Server) writeDraft(ctx context.Context, u *store.User, id, version string, f *pageFields) error {
	err := s.store.Tx(ctx, func(db store.DB) error {
		d, err := store.LockDraft(ctx, db, s.space.ID, id)
		if err != nil {
			return err
		}
		var e *core.Edit
		base := version
		if d != nil {
			if seq, err := store.LastDraftSeq(ctx, db, s.space.ID, id); err != nil {
				return err
			} else if seq > 0 {
				return errBrowserDraft
			}
			base = d.BaseCommit
			if e, err = s.draftEdit(ctx, id, d); err != nil {
				return err
			}
		} else {
			if base == "" {
				if _, base, err = s.space.Source(ctx, id); err != nil {
					return err
				}
			}
			if e, err = s.space.SourceAt(ctx, id, base); err != nil {
				return s.versionError(err)
			}
			if _, err := store.CreateDraft(ctx, db, s.space.ID, id, u.Login, base); err != nil {
				return err
			}
		}
		f.applyTo(e)
		if e.Answers == nil {
			e.Answers = []string{}
		}
		if e.DependsOn == nil {
			e.DependsOn = []string{}
		}
		p, _, err := s.space.Find(ctx, base, id)
		if err != nil {
			return err
		}
		if _, err := s.space.Apply(ctx, p, e); err != nil {
			return err
		}
		content, err := json.Marshal(e)
		if err != nil {
			return err
		}
		return store.WriteDraftContent(ctx, db, s.space.ID, id, u.Login, content)
	})
	if err == nil {
		s.hub.publish(id, 0, map[string]any{"type": "reset", "reason": "gone"})
	}
	return err
}

// versionError explains a version an agent passed that the page does not have.
func (s *Server) versionError(err error) error {
	if errors.Is(err, core.ErrNotFound) {
		return err
	}
	return fmt.Errorf("%w: unknown version of the page; read the page again", core.ErrInvalid)
}

// writeError turns an error of a write tool into what the agent can act on.
func (s *Server) writeError(err error) error {
	var ce *core.ConflictError
	switch {
	case errors.As(err, &ce):
		return errors.New("the page was changed since your version in the same places; read it again and redo your edit")
	case errors.Is(err, core.ErrNotFound):
		return errors.New("page not found")
	case errors.Is(err, core.ErrInvalid):
		return errors.New(strings.TrimPrefix(err.Error(), core.ErrInvalid.Error()+": "))
	case errors.Is(err, errBrowserDraft), errors.Is(err, errNoDraft):
		return err
	}
	return s.toolError(err)
}
