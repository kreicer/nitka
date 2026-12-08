package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"nitka/internal/core"
	"nitka/internal/store"
)

func userOf(r *http.Request) *store.User { return r.Context().Value(ctxKey{}).(*store.User) }

// editor wraps handlers that change the wiki: readers may not.
func (s *Server) editor(h http.HandlerFunc) http.HandlerFunc {
	return s.member(func(w http.ResponseWriter, r *http.Request) {
		if userOf(r).Role == store.RoleReader {
			writeError(w, http.StatusForbidden, "readers cannot edit")
			return
		}
		h(w, r)
	})
}

func (s *Server) routesEdit() {
	s.mux.HandleFunc("POST /api/v1/pages", s.editor(s.createPage))
	s.mux.HandleFunc("GET /api/v1/pages/{id}/source", s.editor(s.getSource))
	s.mux.HandleFunc("POST /api/v1/pages/{id}/save", s.editor(s.savePage))
	s.mux.HandleFunc("POST /api/v1/pages/{id}/delete", s.editor(s.deletePage))
	s.mux.HandleFunc("POST /api/v1/pages/{id}/ack", s.editor(s.ackDep))
	s.mux.HandleFunc("GET /api/v1/pages/{id}/history", s.member(s.history))
	s.mux.HandleFunc("GET /api/v1/pages/{id}/changes/{commit}", s.member(s.change))
	s.mux.HandleFunc("GET /api/v1/pages/{id}/restore/{commit}", s.editor(s.planRestore))
	s.mux.HandleFunc("POST /api/v1/pages/{id}/restore", s.editor(s.restore))
	s.mux.HandleFunc("GET /api/v1/domains", s.member(s.domains))
	s.mux.HandleFunc("POST /api/v1/domains", s.editor(s.setDomain))
	s.mux.HandleFunc("POST /api/v1/domains/rename", s.editor(s.renameDomain))
	s.routesDraft()
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return false
	}
	return true
}

// pageError maps core errors to responses and reports whether err was handled.
func (s *Server) pageError(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, core.ErrNotFound):
		writeError(w, http.StatusNotFound, "page not found")
	case errors.Is(err, core.ErrInvalid):
		writeError(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), core.ErrInvalid.Error()+": "))
	default:
		s.fail(w, err)
	}
	return true
}

func (s *Server) createPage(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Title  string `json:"title"`
		Domain string `json:"domain"`
	}
	if !decode(w, r, &in) {
		return
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		writeError(w, http.StatusBadRequest, "title cannot be empty")
		return
	}
	ctx, login := r.Context(), userOf(r).Login
	id, err := s.space.Create(ctx, login, core.NewPage{Title: title, Domain: strings.TrimSpace(in.Domain)})
	if s.pageError(w, err) {
		return
	}
	// A new page starts as a draft: it is empty until someone publishes it.
	_, commit, err := s.space.Source(ctx, id)
	if s.pageError(w, err) {
		return
	}
	if _, err := store.CreateDraft(ctx, s.store.DB(), s.space.ID, id, login, commit); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": id})
}

type conflictJSON struct {
	Fields       []string   `json:"fields"`
	Body         bool       `json:"body"`
	TheirsCommit string     `json:"theirs_commit"`
	Theirs       *core.Edit `json:"theirs"`
	Ours         *core.Edit `json:"ours"`
}

func (s *Server) getSource(w http.ResponseWriter, r *http.Request) {
	ctx, id, u := r.Context(), r.PathValue("id"), userOf(r)
	edit, commit, err := s.space.Source(ctx, id)
	if s.pageError(w, err) {
		return
	}
	res := map[string]any{"commit": commit, "page": edit, "draft": nil, "conflict": nil}
	if d, err := s.draftView(ctx, id); err != nil {
		s.fail(w, err)
		return
	} else if d != nil {
		res["draft"] = d
	}
	if c, err := store.GetConflict(ctx, s.store.DB(), s.space.ID, id, u.ID); err != nil {
		s.fail(w, err)
		return
	} else if c != nil {
		cj, err := s.conflictView(r, id, c)
		if s.pageError(w, err) {
			return
		}
		res["conflict"] = cj
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) conflictView(r *http.Request, id string, c *store.Conflict) (*conflictJSON, error) {
	theirs, err := s.space.SourceAt(r.Context(), id, c.TheirsCommit)
	if err != nil {
		return nil, err
	}
	var ours core.Edit
	if err := json.Unmarshal(c.Ours, &ours); err != nil {
		return nil, err
	}
	return &conflictJSON{Fields: c.Fields, Body: c.Body, TheirsCommit: c.TheirsCommit, Theirs: theirs, Ours: &ours}, nil
}

type editRequest struct {
	BaseCommit string `json:"base_commit"`
	// Gen and Seq name the draft and its last update that the browser
	// publishes; Gen is "" if there is no draft.
	Gen  string    `json:"gen"`
	Seq  int64     `json:"seq"`
	Page core.Edit `json:"page"`
}

func (s *Server) savePage(w http.ResponseWriter, r *http.Request) {
	var in editRequest
	if !decode(w, r, &in) {
		return
	}
	ctx, id, u := r.Context(), r.PathValue("id"), userOf(r)
	commit, err := s.space.SaveEdit(ctx, u.Login, id, in.BaseCommit, &in.Page)
	var ce *core.ConflictError
	if errors.As(err, &ce) {
		ours, _ := json.Marshal(in.Page)
		c := &store.Conflict{BaseCommit: in.BaseCommit, TheirsCommit: ce.Theirs, Ours: ours, Fields: ce.Fields, Body: ce.Body}
		if err := store.PutConflict(ctx, s.store.DB(), s.space.ID, id, u.ID, c); err != nil {
			s.fail(w, err)
			return
		}
		cj, err := s.conflictView(r, id, c)
		if s.pageError(w, err) {
			return
		}
		writeJSON(w, http.StatusConflict, map[string]any{"error": "the page was changed while you were editing", "conflict": cj})
		return
	}
	if s.pageError(w, err) {
		return
	}
	if err := store.DeleteConflict(ctx, s.store.DB(), s.space.ID, id, u.ID); err != nil {
		s.fail(w, err)
		return
	}
	_, head, err := s.space.Source(ctx, id)
	if s.pageError(w, err) {
		return
	}
	if err := s.settleDraft(ctx, id, u.Login, in.Gen, in.Seq, head); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"commit": commit, "unchanged": commit == ""})
}

func (s *Server) deletePage(w http.ResponseWriter, r *http.Request) {
	ctx, id := r.Context(), r.PathValue("id")
	if s.pageError(w, s.space.Delete(ctx, userOf(r).Login, id)) {
		return
	}
	if err := store.DeleteDraft(ctx, s.store.DB(), s.space.ID, id); err != nil {
		s.fail(w, err)
		return
	}
	s.hub.publish(id, 0, map[string]any{"type": "reset", "reason": "deleted"})
	writeJSON(w, http.StatusOK, map[string]any{})
}

func (s *Server) ackDep(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Dep string `json:"dep"`
	}
	if !decode(w, r, &in) {
		return
	}
	if s.pageError(w, s.space.Ack(r.Context(), userOf(r).Login, r.PathValue("id"), in.Dep)) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	cs, err := s.space.History(r.Context(), r.PathValue("id"))
	if s.pageError(w, err) {
		return
	}
	if cs == nil {
		cs = []core.Commit{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"commits": cs})
}

func (s *Server) change(w http.ResponseWriter, r *http.Request) {
	commit := r.PathValue("commit")
	if !isHex(commit) {
		writeError(w, http.StatusBadRequest, "invalid commit")
		return
	}
	c, err := s.space.ChangeAt(r.Context(), r.PathValue("id"), commit)
	if s.pageError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, c)
}

// planRestore tells what restoring a version brings back, before the user agrees.
func (s *Server) planRestore(w http.ResponseWriter, r *http.Request) {
	ctx, id := r.Context(), r.PathValue("id")
	plan, err := s.space.PlanRestore(ctx, id, r.PathValue("commit"))
	if s.pageError(w, err) {
		return
	}
	d, err := store.GetDraft(ctx, s.store.DB(), s.space.ID, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"plan": plan, "draft": d != nil})
}

// restore brings back a version as a new commit. The draft of the page, if
// any, is discarded: it was made on top of what the restore replaces.
func (s *Server) restore(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Commit string `json:"commit"`
	}
	if !decode(w, r, &in) {
		return
	}
	ctx, id, login := r.Context(), r.PathValue("id"), userOf(r).Login
	plan, err := s.space.PlanRestore(ctx, id, in.Commit)
	if s.pageError(w, err) {
		return
	}
	commit, err := s.space.Restore(ctx, login, plan)
	if ce := (*core.ConflictError)(nil); errors.As(err, &ce) {
		writeError(w, http.StatusConflict, "the page was changed just now, try again")
		return
	}
	if s.pageError(w, err) {
		return
	}
	if err := store.DeleteDraft(ctx, s.store.DB(), s.space.ID, id); err != nil {
		s.fail(w, err)
		return
	}
	s.hub.publish(id, 0, map[string]any{"type": "reset", "reason": "restored", "by": login})
	writeJSON(w, http.StatusOK, map[string]any{"commit": commit, "unchanged": commit == ""})
}

func isHex(s string) bool {
	if len(s) < 7 || len(s) > 64 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func (s *Server) domains(w http.ResponseWriter, r *http.Request) {
	ds, err := s.space.Domains(r.Context())
	if s.pageError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"domains": ds, "colors": core.Colors})
}

func (s *Server) setDomain(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		core.DomainStyle
	}
	if !decode(w, r, &in) {
		return
	}
	if s.pageError(w, s.space.SetDomain(r.Context(), userOf(r).Login, in.Name, in.DomainStyle)) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

func (s *Server) renameDomain(w http.ResponseWriter, r *http.Request) {
	var in struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if !decode(w, r, &in) {
		return
	}
	if s.pageError(w, s.space.RenameDomain(r.Context(), userOf(r).Login, in.From, in.To)) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}
