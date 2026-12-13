package server

import (
	"net/http"
	"strings"
	"time"

	"nitka/internal/mirror"
	"nitka/internal/secret"
	"nitka/internal/store"
)

// SetBox gives the key that seals tokens and keys of outside services.
func (s *Server) SetBox(box *secret.Box) { s.box = box }

// SetMirror turns sending to an outside git repository on. Without it the
// settings answer 503.
func (s *Server) SetMirror(m *mirror.Syncer) { s.mirror = m }

func (s *Server) routesGit() {
	s.mux.HandleFunc("GET /api/v1/git", s.admin(s.gitState))
	s.mux.HandleFunc("PUT /api/v1/git", s.admin(s.setGit))
	s.mux.HandleFunc("POST /api/v1/git/off", s.admin(s.turnOffGit))
	s.mux.HandleFunc("POST /api/v1/git/key", s.admin(s.newGitKey))
	s.mux.HandleFunc("POST /api/v1/git/check", s.admin(s.checkGit))
	s.mux.HandleFunc("POST /api/v1/git/sync", s.admin(s.syncGit))
}

type gitJSON struct {
	URL         string     `json:"url"`
	Auth        string     `json:"auth"`
	Username    string     `json:"username"`
	HasToken    bool       `json:"has_token"`
	PublicKey   string     `json:"public_key"`
	UpToDate    bool       `json:"up_to_date"`
	SyncedAt    *time.Time `json:"synced_at"`
	SyncError   string     `json:"sync_error"`
	Failures    int        `json:"failures"`
	Stopped     bool       `json:"stopped"`
	NextAttempt *time.Time `json:"next_attempt"`
	CheckedAt   *time.Time `json:"checked_at"`
	CheckError  string     `json:"check_error"`
}

func (s *Server) noMirror(w http.ResponseWriter) bool {
	if s.mirror == nil || s.box == nil {
		writeError(w, http.StatusServiceUnavailable, "sending to git is not set up on this server")
		return true
	}
	return false
}

// sendGit answers with the settings and results. The SSH key is made on
// first need, so its public part can be added to the git host beforehand.
func (s *Server) sendGit(w http.ResponseWriter, r *http.Request) {
	ctx, db := r.Context(), s.store.DB()
	rm, err := store.GetRemote(ctx, db, s.space.ID)
	if err == nil && (rm == nil || rm.SSHKey == nil) {
		if err = s.storeNewKey(r); err == nil {
			rm, err = store.GetRemote(ctx, db, s.space.ID)
		}
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	head, err := s.space.Repo.Head(ctx)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, gitJSON{
		URL: rm.URL, Auth: rm.Auth, Username: rm.Username, HasToken: rm.Token != nil, PublicKey: rm.SSHPublic,
		UpToDate: rm.URL != "" && head == rm.SyncedCommit, SyncedAt: rm.SyncedAt, SyncError: rm.SyncError,
		Failures: rm.Failures, Stopped: rm.Failures >= mirror.MaxFailures, NextAttempt: rm.NextAttempt,
		CheckedAt: rm.CheckedAt, CheckError: rm.CheckError,
	})
}

func (s *Server) storeNewKey(r *http.Request) error {
	priv, pub, err := mirror.NewKey()
	if err != nil {
		return err
	}
	return store.SetRemoteKey(r.Context(), s.store.DB(), s.space.ID, s.box.Seal(priv), pub)
}

func (s *Server) gitState(w http.ResponseWriter, r *http.Request) {
	if s.noMirror(w) {
		return
	}
	s.sendGit(w, r)
}

// setGit saves the remote. An empty token keeps the saved one.
func (s *Server) setGit(w http.ResponseWriter, r *http.Request) {
	if s.noMirror(w) {
		return
	}
	var in struct {
		URL      string `json:"url"`
		Username string `json:"username"`
		Token    string `json:"token"`
	}
	if !decode(w, r, &in) {
		return
	}
	url, username, token := strings.TrimSpace(in.URL), strings.TrimSpace(in.Username), strings.TrimSpace(in.Token)
	auth, err := mirror.AuthOf(url)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var sealed []byte
	if auth == mirror.AuthHTTPS {
		old, err := store.GetRemote(r.Context(), s.store.DB(), s.space.ID)
		if err != nil {
			s.fail(w, err)
			return
		}
		switch {
		case username == "":
			writeError(w, http.StatusBadRequest, "enter the login on the git host")
			return
		case token == "" && (old == nil || old.Token == nil):
			writeError(w, http.StatusBadRequest, "enter the access token")
			return
		case token != "":
			sealed = s.box.Seal([]byte(token))
		}
	} else {
		username = ""
	}
	if err := store.SetRemote(r.Context(), s.store.DB(), s.space.ID, url, auth, username, sealed); err != nil {
		s.fail(w, err)
		return
	}
	s.note(r, "", "git.set", url, "")
	s.sendGit(w, r)
}

func (s *Server) turnOffGit(w http.ResponseWriter, r *http.Request) {
	if s.noMirror(w) {
		return
	}
	if err := store.TurnOffRemote(r.Context(), s.store.DB(), s.space.ID); err != nil {
		s.fail(w, err)
		return
	}
	s.note(r, "", "git.off", "", "")
	s.sendGit(w, r)
}

// newGitKey replaces the SSH key; the old one stops working on the git host.
func (s *Server) newGitKey(w http.ResponseWriter, r *http.Request) {
	if s.noMirror(w) {
		return
	}
	if err := s.storeNewKey(r); err != nil {
		s.fail(w, err)
		return
	}
	s.note(r, "", "git.key", "", "")
	s.sendGit(w, r)
}

func (s *Server) checkGit(w http.ResponseWriter, r *http.Request) {
	if s.noMirror(w) {
		return
	}
	if err := s.mirror.CheckNow(r.Context()); err != nil {
		s.fail(w, err)
		return
	}
	s.sendGit(w, r)
}

func (s *Server) syncGit(w http.ResponseWriter, r *http.Request) {
	if s.noMirror(w) {
		return
	}
	if err := s.mirror.SyncNow(r.Context()); err != nil {
		s.fail(w, err)
		return
	}
	s.sendGit(w, r)
}
