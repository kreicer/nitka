package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"nitka/internal/store"
)

// The shared draft of a page is a Yjs document. Browsers send its binary
// updates, the server keeps them in order and passes each one to everyone who
// has the page open (server-sent events); merging is done by Yjs in the
// browsers. The server never reads the document itself.

const (
	maxAwareness = 64 << 10
	ssePing      = 25 * time.Second
	// A browser that falls this far behind is dropped and reconnects, picking
	// up what it missed from the log.
	sseBuffer = 256
)

var errDraftGone = fmt.Errorf("draft gone")

func (s *Server) routesDraft() {
	s.mux.HandleFunc("GET /api/v1/pages/{id}/draft/events", s.editor(s.draftEvents))
	s.mux.HandleFunc("POST /api/v1/pages/{id}/draft/update", s.editor(s.draftUpdate))
	s.mux.HandleFunc("POST /api/v1/pages/{id}/draft/content", s.editor(s.draftContent))
	s.mux.HandleFunc("POST /api/v1/pages/{id}/draft/compact", s.editor(s.draftCompact))
	s.mux.HandleFunc("POST /api/v1/pages/{id}/draft/awareness", s.editor(s.draftAwareness))
	s.mux.HandleFunc("POST /api/v1/pages/{id}/draft/rebase", s.editor(s.draftRebase))
	s.mux.HandleFunc("POST /api/v1/pages/{id}/draft/discard", s.editor(s.discardDraft))
}

// hub passes events of a page to the browsers that have it open.
type hub struct {
	mu   sync.Mutex
	subs map[string]map[*subscriber]struct{}
}

type subscriber struct {
	ch      chan []byte
	dropped bool
}

func newHub() *hub { return &hub{subs: map[string]map[*subscriber]struct{}{}} }

func (h *hub) subscribe(page string) (*subscriber, func()) {
	sub := &subscriber{ch: make(chan []byte, sseBuffer)}
	h.mu.Lock()
	if h.subs[page] == nil {
		h.subs[page] = map[*subscriber]struct{}{}
	}
	h.subs[page][sub] = struct{}{}
	h.mu.Unlock()
	return sub, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.subs[page], sub)
		if len(h.subs[page]) == 0 {
			delete(h.subs, page)
		}
		if !sub.dropped {
			sub.dropped = true
			close(sub.ch)
		}
	}
}

// publish sends an event to every browser on the page. id is the SSE event
// id, 0 for events that are not part of the log.
func (h *hub) publish(page string, id int64, event any) {
	data, err := json.Marshal(event)
	if err != nil {
		return
	}
	frame := fmt.Appendf(nil, "data: %s\n\n", data)
	if id > 0 {
		frame = fmt.Appendf(nil, "id: %d\ndata: %s\n\n", id, data)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for sub := range h.subs[page] {
		select {
		case sub.ch <- frame:
		default:
			sub.dropped = true
			close(sub.ch)
			delete(h.subs[page], sub)
		}
	}
}

type updateEvent struct {
	Type string `json:"type"`
	Gen  string `json:"gen"`
	Base string `json:"base"`
	Seq  int64  `json:"seq"`
	Data []byte `json:"data"`
	By   string `json:"by"`
}

func (s *Server) draftEvents(w http.ResponseWriter, r *http.Request) {
	ctx, id := r.Context(), r.PathValue("id")
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming is not supported")
		return
	}
	// Subscribe before reading the log, so nothing falls in between; an
	// update that comes twice is harmless to Yjs.
	sub, stop := s.hub.subscribe(id)
	defer stop()

	after, _ := strconv.ParseInt(r.Header.Get("Last-Event-ID"), 10, 64)
	if after == 0 {
		after, _ = strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, "retry: 2000\n\n")
	if err := s.sendMissed(ctx, w, id, after); err != nil {
		s.log.Error("draft events", "err", err)
		return
	}
	flusher.Flush()

	ping := time.NewTicker(ssePing)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case frame, ok := <-sub.ch:
			if !ok {
				return
			}
			if _, err := w.Write(frame); err != nil {
				return
			}
			flusher.Flush()
		case <-ping.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// sendMissed writes the updates of the draft after seq, for a browser that
// reconnects. A browser that had a draft which is gone now is told to reload.
func (s *Server) sendMissed(ctx context.Context, w http.ResponseWriter, id string, after int64) error {
	if after == 0 {
		return nil
	}
	db := s.store.DB()
	d, err := store.GetDraft(ctx, db, s.space.ID, id)
	if err != nil {
		return err
	}
	if d == nil {
		data, _ := json.Marshal(map[string]string{"type": "reset", "reason": "gone"})
		_, err := fmt.Fprintf(w, "data: %s\n\n", data)
		return err
	}
	ups, err := store.DraftUpdates(ctx, db, s.space.ID, id, after)
	if err != nil {
		return err
	}
	for _, u := range ups {
		data, _ := json.Marshal(updateEvent{Type: "update", Gen: d.Gen, Base: d.BaseCommit, Seq: u.Seq, Data: u.Data})
		if _, err := fmt.Fprintf(w, "id: %d\ndata: %s\n\n", u.Seq, data); err != nil {
			return err
		}
	}
	return nil
}

// draftJSON is the draft as the editor loads it: the whole log.
type draftJSON struct {
	Gen        string          `json:"gen"`
	BaseCommit string          `json:"base_commit"`
	User       string          `json:"user"`
	UpdatedAt  time.Time       `json:"updated_at"`
	Content    json.RawMessage `json:"content"`
	Updates    [][]byte        `json:"updates"`
	Seq        int64           `json:"seq"`
}

func (s *Server) draftView(ctx context.Context, id string) (*draftJSON, error) {
	db := s.store.DB()
	d, err := store.GetDraft(ctx, db, s.space.ID, id)
	if err != nil || d == nil {
		return nil, err
	}
	ups, err := store.DraftUpdates(ctx, db, s.space.ID, id, 0)
	if err != nil {
		return nil, err
	}
	res := &draftJSON{Gen: d.Gen, BaseCommit: d.BaseCommit, User: d.User, UpdatedAt: d.UpdatedAt, Content: d.Content, Updates: [][]byte{}}
	for _, u := range ups {
		res.Updates = append(res.Updates, u.Data)
		res.Seq = u.Seq
	}
	return res, nil
}

// lockDraft locks the draft and checks that the browser writes into the one it
// has. An empty gen means the browser has no draft yet: it may start one, or
// join one that started on the same commit, because every browser builds the
// first state of a draft from that commit in the same way.
func lockDraft(ctx context.Context, db store.DB, space int64, id, login, gen, base string, create bool) (*store.Draft, error) {
	for range 2 {
		d, err := store.LockDraft(ctx, db, space, id)
		if err != nil {
			return nil, err
		}
		switch {
		case d == nil && (gen != "" || !create):
			return nil, errDraftGone
		case d == nil:
			created, err := store.CreateDraft(ctx, db, space, id, login, base)
			if err != nil {
				return nil, err
			}
			if created == "" {
				continue
			}
			return &store.Draft{Gen: created, BaseCommit: base}, nil
		case gen == "" && d.BaseCommit == base:
			// A draft an agent wrote is a snapshot without a log: a browser
			// that does not have it yet loads it first.
			if d.Content != nil {
				if seq, err := store.LastDraftSeq(ctx, db, space, id); err != nil {
					return nil, err
				} else if seq == 0 {
					return nil, errDraftGone
				}
			}
			return d, nil
		case gen == d.Gen:
			return d, nil
		default:
			return nil, errDraftGone
		}
	}
	return nil, errDraftGone
}

func draftGone(w http.ResponseWriter) {
	writeJSON(w, http.StatusConflict, map[string]string{"error": "the draft was published or discarded", "reason": "gone"})
}

func (s *Server) draftUpdate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Gen        string `json:"gen"`
		BaseCommit string `json:"base_commit"`
		Update     []byte `json:"update"`
	}
	if !decode(w, r, &in) {
		return
	}
	ctx, id, u := r.Context(), r.PathValue("id"), userOf(r)
	if len(in.Update) == 0 || in.BaseCommit == "" {
		writeError(w, http.StatusBadRequest, "update and base_commit are required")
		return
	}
	if p, err := store.GetPage(ctx, s.store.DB(), s.space.ID, id); err != nil {
		s.fail(w, err)
		return
	} else if p == nil {
		writeError(w, http.StatusNotFound, "page not found")
		return
	}
	var d *store.Draft
	var seq int64
	err := s.store.Tx(ctx, func(db store.DB) error {
		var err error
		if d, err = lockDraft(ctx, db, s.space.ID, id, u.Login, in.Gen, in.BaseCommit, true); err != nil {
			return err
		}
		seq, err = store.AppendDraftUpdate(ctx, db, s.space.ID, id, u.Login, in.Update)
		return err
	})
	if err == errDraftGone {
		draftGone(w)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	s.hub.publish(id, seq, updateEvent{Type: "update", Gen: d.Gen, Base: d.BaseCommit, Seq: seq, Data: in.Update, By: u.Login})
	writeJSON(w, http.StatusOK, map[string]any{"gen": d.Gen, "base_commit": d.BaseCommit, "seq": seq})
}

// draftContent stores a JSON snapshot of the draft: files it links to must
// not count as unused.
func (s *Server) draftContent(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Gen  string          `json:"gen"`
		Page json.RawMessage `json:"page"`
	}
	if !decode(w, r, &in) {
		return
	}
	ctx, id := r.Context(), r.PathValue("id")
	err := s.store.Tx(ctx, func(db store.DB) error {
		if _, err := lockDraft(ctx, db, s.space.ID, id, "", in.Gen, "", false); err != nil {
			return err
		}
		return store.SetDraftContent(ctx, db, s.space.ID, id, in.Page)
	})
	s.draftDone(w, err)
}

// draftCompact replaces the log up to seq with one state that holds it all.
func (s *Server) draftCompact(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Gen   string `json:"gen"`
		Seq   int64  `json:"seq"`
		State []byte `json:"state"`
	}
	if !decode(w, r, &in) {
		return
	}
	ctx, id := r.Context(), r.PathValue("id")
	if in.Seq <= 0 || len(in.State) == 0 {
		writeError(w, http.StatusBadRequest, "seq and state are required")
		return
	}
	err := s.store.Tx(ctx, func(db store.DB) error {
		if _, err := lockDraft(ctx, db, s.space.ID, id, "", in.Gen, "", false); err != nil {
			return err
		}
		return store.CompactDraft(ctx, db, s.space.ID, id, in.Seq, in.State)
	})
	s.draftDone(w, err)
}

// draftAwareness passes on who is on the page and where their cursor is; it is
// not stored.
func (s *Server) draftAwareness(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Data []byte `json:"data"`
	}
	if !decode(w, r, &in) {
		return
	}
	if len(in.Data) == 0 || len(in.Data) > maxAwareness {
		writeError(w, http.StatusBadRequest, "invalid awareness update")
		return
	}
	s.hub.publish(r.PathValue("id"), 0, map[string]any{"type": "awareness", "data": in.Data})
	writeJSON(w, http.StatusOK, map[string]any{})
}

// draftRebase moves the draft onto a newer commit after the editor merged the
// changes made there by hand.
func (s *Server) draftRebase(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Gen        string `json:"gen"`
		BaseCommit string `json:"base_commit"`
	}
	if !decode(w, r, &in) {
		return
	}
	ctx, id := r.Context(), r.PathValue("id")
	err := s.store.Tx(ctx, func(db store.DB) error {
		if _, err := lockDraft(ctx, db, s.space.ID, id, "", in.Gen, "", false); err != nil {
			return err
		}
		return store.SetDraftBase(ctx, db, s.space.ID, id, in.BaseCommit)
	})
	if err == nil {
		s.hub.publish(id, 0, map[string]any{"type": "rebased", "gen": in.Gen, "base": in.BaseCommit})
	}
	s.draftDone(w, err)
}

func (s *Server) discardDraft(w http.ResponseWriter, r *http.Request) {
	ctx, id, u := r.Context(), r.PathValue("id"), userOf(r)
	err := s.store.Tx(ctx, func(db store.DB) error {
		if err := store.DeleteDraft(ctx, db, s.space.ID, id); err != nil {
			return err
		}
		return store.DeleteConflict(ctx, db, s.space.ID, id, u.ID)
	})
	if err == nil {
		s.hub.publish(id, 0, map[string]any{"type": "reset", "reason": "discarded", "by": u.Login})
	}
	s.draftDone(w, err)
}

func (s *Server) draftDone(w http.ResponseWriter, err error) {
	switch {
	case err == errDraftGone:
		draftGone(w)
	case err != nil:
		s.fail(w, err)
	default:
		writeJSON(w, http.StatusOK, map[string]any{})
	}
}

// settleDraft runs after a publish of the draft gen up to update seq. If
// nobody wrote into the draft since, it is done; otherwise the newer changes
// stay a draft on top of the published commit.
func (s *Server) settleDraft(ctx context.Context, id, login, gen string, seq int64, commit string) error {
	kept := false
	err := s.store.Tx(ctx, func(db store.DB) error {
		d, err := store.LockDraft(ctx, db, s.space.ID, id)
		if err != nil || d == nil || d.Gen != gen {
			return err
		}
		last, err := store.LastDraftSeq(ctx, db, s.space.ID, id)
		if err != nil {
			return err
		}
		if last > seq {
			kept = true
			return store.SetDraftBase(ctx, db, s.space.ID, id, commit)
		}
		return store.DeleteDraft(ctx, db, s.space.ID, id)
	})
	if err != nil || gen == "" {
		return err
	}
	s.hub.publish(id, 0, map[string]any{"type": "published", "gen": gen, "commit": commit, "kept": kept, "by": login})
	return nil
}
