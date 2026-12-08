package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitka/internal/core"
	"nitka/internal/store"
)

const mcpInstructions = `Nitka is the team wiki. Search it and read pages before answering questions about the team's work.
Every page knows which pages it relies on. When one of them changes, the page is marked possibly_outdated until someone checks it.
When your answer relies on a page that has warnings, tell the user plainly: say which page may be outdated and why.
Pages name their author by login; list_people tells who is who and whom to ask.`

const mcpWriteInstructions = `You may also change the wiki for the user. Read a page before changing it and pass its version to update_page.
Changes go into the draft of the page, where people review and publish them, unless the user asked you to publish.
When a page relies on another one, list it in depends_on; when you checked a changed dependency, call mark_reviewed.
Fill summary and answers in the page language: they help other agents find the page.`

// mcpHandler serves the wiki to agents over MCP (Streamable HTTP). Every
// request carries a personal key and is served as that user.
func (s *Server) mcpHandler() http.Handler {
	h := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		info := auth.TokenInfoFromContext(r.Context()).Extra
		return s.mcpServer(info["user"].(*store.User), info["apikey"].(*store.APIKey), baseURL(r))
	}, &mcp.StreamableHTTPOptions{
		Stateless:    true,
		JSONResponse: true,
		// Every request needs a key, which a DNS-rebinding page does not have;
		// the check would reject a reverse proxy on the same host.
		DisableLocalhostProtection: true,
	})
	limited := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := auth.TokenInfoFromContext(r.Context()).Extra["key"].(string)
		if !s.mcpRates.allow(key) {
			w.Header().Set("Retry-After", "1")
			http.Error(w, "too many requests", http.StatusTooManyRequests)
			return
		}
		h.ServeHTTP(w, r)
	})
	authed := auth.RequireBearerToken(s.verifyKey, &auth.RequireBearerTokenOptions{AllowMissingExpiration: true})(limited)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if d := s.ipFails.locked(s.clientIP(r)); d > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(int(d.Seconds())+1))
			http.Error(w, "too many attempts with wrong keys", http.StatusTooManyRequests)
			return
		}
		authed.ServeHTTP(w, r)
	})
}

func (s *Server) verifyKey(ctx context.Context, token string, r *http.Request) (*auth.TokenInfo, error) {
	hash := tokenHash(token)
	u, k, space, err := store.KeyUser(ctx, s.store.DB(), hash)
	if err != nil {
		s.log.Error("mcp key check failed", "err", err)
		return nil, errors.New("internal error")
	}
	if u == nil || space != s.space.ID {
		s.failed(r, "")
		return nil, auth.ErrInvalidToken
	}
	return &auth.TokenInfo{UserID: u.Login, Extra: map[string]any{"user": u, "apikey": k, "key": hash}}, nil
}

func baseURL(r *http.Request) string {
	scheme := "http"
	if secure(r) {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

type searchIn struct {
	Query  string `json:"query" jsonschema:"words to look for; word beginnings and small typos match"`
	Domain string `json:"domain,omitempty" jsonschema:"only pages of this domain (topic)"`
}

type searchResult struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Domain    string `json:"domain"`
	Freshness string `json:"freshness" jsonschema:"current or possibly_outdated"`
	Summary   string `json:"summary,omitempty"`
	Snippet   string `json:"snippet"`
	URL       string `json:"url" jsonschema:"the page in the browser, for the user"`
}

type searchOut struct {
	Results []searchResult `json:"results"`
}

type readIn struct {
	ID string `json:"id" jsonschema:"page id from search results"`
}

type readOut struct {
	*core.AgentPage
	URL   string    `json:"url" jsonschema:"the page in the browser, for the user"`
	Draft *draftOut `json:"draft,omitempty" jsonschema:"unpublished changes of the page"`
}

type draftOut struct {
	By        string    `json:"by" jsonschema:"who changed the draft last"`
	InBrowser bool      `json:"in_browser" jsonschema:"people edit this draft in the browser: only they can change, publish or discard it"`
	Title     string    `json:"title,omitempty"`
	Summary   string    `json:"summary,omitempty"`
	Answers   []string  `json:"answers,omitempty"`
	DependsOn []string  `json:"depends_on,omitempty"`
	Text      string    `json:"text,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// draftOf shows an agent the draft of a page, or nil.
func (s *Server) draftOf(ctx context.Context, id string) (*draftOut, error) {
	db := s.store.DB()
	d, err := store.GetDraft(ctx, db, s.space.ID, id)
	if err != nil || d == nil {
		return nil, err
	}
	seq, err := store.LastDraftSeq(ctx, db, s.space.ID, id)
	if err != nil {
		return nil, err
	}
	out := &draftOut{By: d.User, InBrowser: seq > 0, UpdatedAt: d.UpdatedAt}
	var e core.Edit
	if d.Content != nil && json.Unmarshal(d.Content, &e) == nil {
		out.Title, out.Summary, out.Answers, out.DependsOn, out.Text = e.Title, e.Summary, e.Answers, e.DependsOn, e.Body
	}
	return out, nil
}

type outdatedOut struct {
	Pages []core.AgentOutdated `json:"pages"`
}

type person struct {
	Login string `json:"login"`
	Role  string `json:"role" jsonschema:"reader, editor or admin"`
	Pages int    `json:"pages" jsonschema:"number of pages they are the author of"`
	store.Profile
}

type peopleOut struct {
	People []person `json:"people"`
}

var readOnly = &mcp.ToolAnnotations{ReadOnlyHint: true}

func (s *Server) mcpServer(u *store.User, k *store.APIKey, base string) *mcp.Server {
	instructions := mcpInstructions
	canWrite := k.CanWrite && u.Role != store.RoleReader
	if canWrite {
		instructions += "\n" + mcpWriteInstructions
	}
	srv := mcp.NewServer(&mcp.Implementation{Name: "nitka", Title: "Nitka wiki"}, &mcp.ServerOptions{Instructions: instructions})
	url := func(id string) string { return base + "/p/" + id }

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "search",
		Description: "Search the wiki by words in titles, summaries and text. Results show whether a page is possibly outdated; read a page before relying on it.",
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in searchIn) (*mcp.CallToolResult, searchOut, error) {
		hits, err := s.space.Search(ctx, in.Query, in.Domain)
		if err != nil {
			return nil, searchOut{}, s.toolError(err)
		}
		out := searchOut{Results: []searchResult{}}
		marks := strings.NewReplacer(store.MarkStart, "", store.MarkStop, "")
		for _, h := range hits {
			out.Results = append(out.Results, searchResult{
				ID: h.ID, Title: h.Title, Domain: h.Domain, Freshness: h.Freshness,
				Summary: h.Summary, Snippet: marks.Replace(h.Snippet), URL: url(h.ID),
			})
		}
		return nil, out, nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name: "read_page",
		Description: "Read a page: its Markdown text, the pages it relies on with what changed in them since the last check, " +
			"and warnings about outdated pages, including ones further up the chain. " +
			"If there are warnings and your answer relies on this page, tell the user.",
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in readIn) (*mcp.CallToolResult, readOut, error) {
		p, err := s.space.AgentView(ctx, strings.TrimSpace(in.ID))
		if errors.Is(err, core.ErrNotFound) {
			return nil, readOut{}, errors.New("page not found")
		}
		if err != nil {
			return nil, readOut{}, s.toolError(err)
		}
		out := readOut{AgentPage: p, URL: url(p.ID)}
		if u.Role != store.RoleReader {
			if out.Draft, err = s.draftOf(ctx, p.ID); err != nil {
				return nil, readOut{}, s.toolError(err)
			}
		}
		return nil, out, nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name: "list_people",
		Description: "List the members of the wiki: login, name, what they do in the team, a few words about them and their access role. " +
			"Pages name their author by login; use this to tell who is who and whom to ask.",
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, peopleOut, error) {
		ms, err := store.ListMembers(ctx, s.store.DB(), s.space.ID)
		if err != nil {
			return nil, peopleOut{}, s.toolError(err)
		}
		out := peopleOut{People: []person{}}
		for _, m := range ms {
			out.People = append(out.People, person{Login: m.Login, Role: m.Role, Pages: m.Pages, Profile: m.Profile})
		}
		return nil, out, nil
	})

	if u.Role != store.RoleReader {
		mcp.AddTool(srv, &mcp.Tool{
			Name:        "list_outdated",
			Description: "List pages marked possibly outdated, with the pages they rely on that changed. Use it to find what in the wiki needs checking.",
			Annotations: readOnly,
		}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, outdatedOut, error) {
			ps, err := s.space.AgentOutdatedList(ctx)
			if err != nil {
				return nil, outdatedOut{}, s.toolError(err)
			}
			return nil, outdatedOut{Pages: ps}, nil
		})
	}
	if canWrite {
		s.addWriteTools(srv, u, k, url)
	}
	return srv
}

func (s *Server) toolError(err error) error {
	s.log.Error("mcp tool failed", "err", err)
	return errors.New("internal error")
}
