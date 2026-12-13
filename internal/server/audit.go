package server

import (
	"context"
	"net/http"
	"strconv"

	"nitka/internal/store"
)

const (
	auditPage    = 100
	maxAuditDays = 3650
)

func (s *Server) routesAudit() {
	s.mux.HandleFunc("GET /api/v1/audit", s.admin(s.listAudit))
	s.mux.HandleFunc("PUT /api/v1/audit/settings", s.admin(s.setAuditSettings))
}

// note puts an action in the log. The actor is the signed-in user unless
// given: someone signing in or taking a link is not signed in yet. A failure
// to write does not undo the action.
func (s *Server) note(r *http.Request, actor, action, target, detail string) {
	if actor == "" {
		if u, ok := r.Context().Value(ctxKey{}).(*store.User); ok {
			actor = u.Login
		}
	}
	e := store.AuditEntry{Actor: actor, Action: action, Target: target, Detail: detail, IP: s.clientIP(r)}
	if err := store.AddAudit(context.WithoutCancel(r.Context()), s.store.DB(), s.space.ID, e); err != nil {
		s.log.Error("audit log", "action", action, "err", err)
	}
}

// PruneAudit deletes log entries older than the wiki keeps.
func (s *Server) PruneAudit(ctx context.Context) error {
	return store.PruneAudit(ctx, s.store.DB(), s.space.ID)
}

func (s *Server) listAudit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	es, err := store.AuditLog(ctx, s.store.DB(), s.space.ID, r.URL.Query().Get("who"), before, auditPage+1)
	if err != nil {
		s.fail(w, err)
		return
	}
	days, err := store.AuditDays(ctx, s.store.DB(), s.space.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	more := len(es) > auditPage
	if more {
		es = es[:auditPage]
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": es, "more": more, "days": days})
}

// setAuditSettings keeps the log for days, or forever for null.
func (s *Server) setAuditSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Days *int `json:"days"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Days != nil && (*in.Days < 1 || *in.Days > maxAuditDays) {
		writeError(w, http.StatusBadRequest, "keep the log from 1 to 3650 days")
		return
	}
	if err := store.SetAuditDays(r.Context(), s.store.DB(), s.space.ID, in.Days); err != nil {
		s.fail(w, err)
		return
	}
	detail := "forever"
	if in.Days != nil {
		detail = strconv.Itoa(*in.Days)
	}
	s.note(r, "", "log.keep", "", detail)
	writeJSON(w, http.StatusOK, map[string]any{"days": in.Days})
}
