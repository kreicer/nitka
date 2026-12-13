package server

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"nitka/internal/store"
)

const (
	inviteTTL = 7 * 24 * time.Hour
	resetTTL  = 24 * time.Hour
)

func (s *Server) routesPeople() {
	s.mux.HandleFunc("GET /api/v1/members", s.member(s.listMembers))
	s.mux.HandleFunc("POST /api/v1/members/{id}/role", s.admin(s.setRole))
	s.mux.HandleFunc("POST /api/v1/members/{id}/delete", s.admin(s.removeMember))
	s.mux.HandleFunc("POST /api/v1/members/{id}/reset", s.admin(s.resetLink))
	s.mux.HandleFunc("GET /api/v1/invites", s.admin(s.listInvites))
	s.mux.HandleFunc("POST /api/v1/invites", s.admin(s.createInvite))
	s.mux.HandleFunc("POST /api/v1/invites/{id}/delete", s.admin(s.deleteInvite))
	s.mux.HandleFunc("GET /api/v1/auth/link/{token}", s.peekLink)
	s.mux.HandleFunc("POST /api/v1/auth/invite", s.acceptInvite)
	s.mux.HandleFunc("POST /api/v1/auth/reset", s.resetPassword)
	s.mux.HandleFunc("POST /api/v1/pages/{id}/author", s.editor(s.setAuthor))
	s.mux.HandleFunc("POST /api/v1/account/password", s.member(s.changePassword))
	s.mux.HandleFunc("POST /api/v1/account/login", s.member(s.changeLogin))
	s.mux.HandleFunc("POST /api/v1/account/profile", s.member(s.setProfile))
}

func (s *Server) setProfile(w http.ResponseWriter, r *http.Request) {
	var in store.Profile
	if !decode(w, r, &in) {
		return
	}
	in.Name, in.Job, in.About = strings.TrimSpace(in.Name), strings.TrimSpace(in.Job), strings.TrimSpace(in.About)
	for _, f := range []struct {
		v, what string
		max     int
	}{{in.Name, "name", 80}, {in.Job, "role", 80}, {in.About, "about", 500}} {
		if utf8.RuneCountInString(f.v) > f.max {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("the %s is longer than %d characters", f.what, f.max))
			return
		}
	}
	if err := store.SetProfile(r.Context(), s.store.DB(), userOf(r).ID, in); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

// changePassword ends the other sessions of the user and keeps this one.
func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Current  string `json:"current"`
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	u := userOf(r)
	old, err := store.PasswordHash(r.Context(), s.store.DB(), u.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(old), []byte(in.Current)) != nil {
		writeError(w, http.StatusBadRequest, "the current password is wrong")
		return
	}
	hash, ok := checkPassword(w, in.Password)
	if !ok {
		return
	}
	if err := store.SetPassword(r.Context(), s.store.DB(), u.ID, hash); err != nil {
		s.fail(w, err)
		return
	}
	s.note(r, "", "account.password", "", "")
	if err := s.startSession(w, r, u); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

// changeLogin renames the user and rewrites the author of their pages in one
// commit; older commits keep the old name.
func (s *Server) changeLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Login string `json:"login"`
	}
	if !decode(w, r, &in) {
		return
	}
	ctx, u, login := r.Context(), userOf(r), strings.TrimSpace(in.Login)
	if !checkLogin(w, login) {
		return
	}
	if login == u.Login {
		writeJSON(w, http.StatusOK, map[string]any{"user": userJSON{u.Login, u.Role}})
		return
	}
	free, err := store.LoginFree(ctx, s.store.DB(), login)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !free {
		writeError(w, http.StatusConflict, "login is taken")
		return
	}
	if err := s.space.TransferPages(ctx, login, u.Login, login, "Renamed "+u.Login+" to "+login); err != nil {
		s.fail(w, err)
		return
	}
	if err := store.RenameUser(ctx, s.store.DB(), u.ID, login); errors.Is(err, store.ErrLoginTaken) {
		s.space.TransferPages(ctx, u.Login, login, u.Login, "Renamed "+login+" back to "+u.Login)
		writeError(w, http.StatusConflict, "login is taken")
		return
	} else if err != nil {
		s.fail(w, err)
		return
	}
	s.note(r, login, "account.login", "", u.Login)
	writeJSON(w, http.StatusOK, map[string]any{"user": userJSON{login, u.Role}})
}

func (s *Server) admin(h http.HandlerFunc) http.HandlerFunc {
	return s.member(func(w http.ResponseWriter, r *http.Request) {
		if userOf(r).Role != store.RoleAdmin {
			writeError(w, http.StatusForbidden, "only an admin can do this")
			return
		}
		h(w, r)
	})
}

func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// NewResetLink creates a password reset link for a member and returns its
// path. The admin command uses it when no admin can sign in.
func NewResetLink(ctx context.Context, st *store.Store, space int64, userID, by int64) (string, error) {
	token, err := newToken()
	if err != nil {
		return "", err
	}
	err = st.Tx(ctx, func(db store.DB) error {
		return store.CreateLink(ctx, db, space, store.LinkReset, "", userID, by, tokenHash(token), time.Now().Add(resetTTL))
	})
	return "/reset/" + token, err
}

// target is the member named by the {id} in the path, or nil after an error response.
func (s *Server) target(w http.ResponseWriter, r *http.Request) *store.User {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid member id")
		return nil
	}
	u, err := store.MemberByID(r.Context(), s.store.DB(), s.space.ID, id)
	if err != nil {
		s.fail(w, err)
		return nil
	}
	if u == nil {
		writeError(w, http.StatusNotFound, "member not found")
	}
	return u
}

func (s *Server) listMembers(w http.ResponseWriter, r *http.Request) {
	ms, err := store.ListMembers(r.Context(), s.store.DB(), s.space.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"members": ms})
}

func (s *Server) setRole(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Role string `json:"role"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !store.ValidRole(in.Role) {
		writeError(w, http.StatusBadRequest, "unknown role")
		return
	}
	u := s.target(w, r)
	if u == nil {
		return
	}
	old := u.Role
	err := s.store.Tx(r.Context(), func(db store.DB) error { return store.SetRole(r.Context(), db, s.space.ID, u, in.Role) })
	if errors.Is(err, store.ErrLastAdmin) {
		writeError(w, http.StatusBadRequest, "the wiki needs at least one admin")
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	if old != in.Role {
		s.note(r, "", "member.role", u.Login, old+" → "+in.Role)
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

// removeMember hands the pages of the member to the admin who removes them.
func (s *Server) removeMember(w http.ResponseWriter, r *http.Request) {
	me := userOf(r)
	u := s.target(w, r)
	if u == nil {
		return
	}
	if u.ID == me.ID {
		writeError(w, http.StatusBadRequest, "you cannot remove yourself")
		return
	}
	if err := s.space.TransferPages(r.Context(), me.Login, u.Login, me.Login, "Transferred pages of "+u.Login+" to "+me.Login); err != nil {
		s.fail(w, err)
		return
	}
	err := s.store.Tx(r.Context(), func(db store.DB) error { return store.RemoveMember(r.Context(), db, s.space.ID, u) })
	if errors.Is(err, store.ErrLastAdmin) {
		writeError(w, http.StatusBadRequest, "the wiki needs at least one admin")
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	s.note(r, "", "member.remove", u.Login, "")
	writeJSON(w, http.StatusOK, map[string]any{})
}

func (s *Server) resetLink(w http.ResponseWriter, r *http.Request) {
	u := s.target(w, r)
	if u == nil {
		return
	}
	path, err := NewResetLink(r.Context(), s.store, s.space.ID, u.ID, userOf(r).ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.note(r, "", "member.password_link", u.Login, "")
	writeJSON(w, http.StatusOK, map[string]any{"path": path, "expires": time.Now().Add(resetTTL)})
}

func (s *Server) listInvites(w http.ResponseWriter, r *http.Request) {
	ls, err := store.ListInvites(r.Context(), s.store.DB(), s.space.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"invites": ls})
}

func (s *Server) createInvite(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Role string `json:"role"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !store.ValidRole(in.Role) {
		writeError(w, http.StatusBadRequest, "unknown role")
		return
	}
	token, err := newToken()
	if err != nil {
		s.fail(w, err)
		return
	}
	err = s.store.Tx(r.Context(), func(db store.DB) error {
		return store.CreateLink(r.Context(), db, s.space.ID, store.LinkInvite, in.Role, 0, userOf(r).ID, tokenHash(token), time.Now().Add(inviteTTL))
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	s.note(r, "", "invite.create", "", in.Role)
	writeJSON(w, http.StatusOK, map[string]any{"path": "/invite/" + token})
}

func (s *Server) deleteInvite(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid invite id")
		return
	}
	ok, err := store.DeleteInvite(r.Context(), s.store.DB(), s.space.ID, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "invite not found")
		return
	}
	s.note(r, "", "invite.revoke", "", "")
	writeJSON(w, http.StatusOK, map[string]any{})
}

const deadLink = "this link has expired or was already used, ask an admin for a new one"

func (s *Server) peekLink(w http.ResponseWriter, r *http.Request) {
	l, err := store.PeekLink(r.Context(), s.store.DB(), s.space.ID, tokenHash(r.PathValue("token")))
	if err != nil {
		s.fail(w, err)
		return
	}
	if l == nil {
		writeError(w, http.StatusNotFound, deadLink)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"kind": l.Kind, "role": l.Role, "login": l.Login})
}

func (s *Server) acceptInvite(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token    string `json:"token"`
		Login    string `json:"login"`
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Login = strings.TrimSpace(in.Login)
	hash, ok := checkCredentials(w, in.Login, in.Password)
	if !ok {
		return
	}
	var u *store.User
	err := s.store.Tx(r.Context(), func(db store.DB) error {
		l, err := store.TakeLink(r.Context(), db, s.space.ID, store.LinkInvite, tokenHash(in.Token))
		if err != nil || l == nil {
			return err
		}
		u, err = store.CreateMember(r.Context(), db, s.space.ID, in.Login, hash, l.Role)
		return err
	})
	switch {
	case errors.Is(err, store.ErrLoginTaken):
		writeError(w, http.StatusConflict, "login is taken")
		return
	case err != nil:
		s.fail(w, err)
		return
	case u == nil:
		writeError(w, http.StatusNotFound, deadLink)
		return
	}
	s.note(r, u.Login, "member.join", "", u.Role)
	if err := s.startSession(w, r, u); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": userJSON{u.Login, u.Role}})
}

func (s *Server) resetPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	hash, ok := checkPassword(w, in.Password)
	if !ok {
		return
	}
	var u *store.User
	err := s.store.Tx(r.Context(), func(db store.DB) error {
		l, err := store.TakeLink(r.Context(), db, s.space.ID, store.LinkReset, tokenHash(in.Token))
		if err != nil || l == nil {
			return err
		}
		if u, err = store.MemberByID(r.Context(), db, s.space.ID, l.UserID); err != nil || u == nil {
			return err
		}
		return store.SetPassword(r.Context(), db, u.ID, hash)
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	if u == nil {
		writeError(w, http.StatusNotFound, deadLink)
		return
	}
	s.note(r, u.Login, "account.password_reset", "", "")
	s.signIn(w, r, u)
}

// setAuthor lets the author give the page away; anyone else needs to be an admin.
func (s *Server) setAuthor(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Login string `json:"login"`
	}
	if !decode(w, r, &in) {
		return
	}
	ctx, me, id := r.Context(), userOf(r), r.PathValue("id")
	v, err := s.space.View(ctx, id)
	if s.pageError(w, err) {
		return
	}
	if me.Role != store.RoleAdmin && v.Author != me.Login {
		writeError(w, http.StatusForbidden, "only the author or an admin can hand the page over")
		return
	}
	to, err := store.MemberByLogin(ctx, s.store.DB(), s.space.ID, in.Login)
	if err != nil {
		s.fail(w, err)
		return
	}
	if to == nil || to.Role == store.RoleReader {
		writeError(w, http.StatusBadRequest, "the author must be an editor or an admin of the wiki")
		return
	}
	if to.Login == v.Author {
		writeJSON(w, http.StatusOK, map[string]any{})
		return
	}
	if s.pageError(w, s.space.SetAuthor(ctx, me.Login, id, to.Login)) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

func checkPassword(w http.ResponseWriter, password string) (string, bool) {
	if !passwordRe.MatchString(password) || len(password) < minPassword || len(password) > maxPassword ||
		!strings.ContainsAny(password, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ") ||
		!strings.ContainsAny(password, "0123456789") || !specialRe.MatchString(password) {
		writeError(w, http.StatusBadRequest,
			"password must be 12 to 72 Latin letters, digits and signs, with at least one letter, digit and sign")
		return "", false
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not hash the password")
		return "", false
	}
	return string(hash), true
}

func checkLogin(w http.ResponseWriter, login string) bool {
	if n := len([]rune(login)); !loginRe.MatchString(login) || n < minLoginChars || n > maxLoginChars {
		writeError(w, http.StatusBadRequest,
			"login must be 3 to 64 letters, digits, dots, hyphens or underscores")
		return false
	}
	return true
}

func checkCredentials(w http.ResponseWriter, login, password string) (string, bool) {
	if !checkLogin(w, login) {
		return "", false
	}
	return checkPassword(w, password)
}
