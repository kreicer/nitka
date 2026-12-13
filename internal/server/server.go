// Package server is the HTTP API and the embedded web UI.
package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"nitka/internal/backup"
	"nitka/internal/core"
	"nitka/internal/files"
	"nitka/internal/mirror"
	"nitka/internal/secret"
	"nitka/internal/store"
)

const (
	cookieName   = "nitka_session"
	sessionTTL   = 30 * 24 * time.Hour
	fallbackPage = "200.html"
	maxJSONBody  = 1 << 20
	// An agent may send a file of up to maxAgentFile in base64 with a request.
	maxMCPBody    = 2 << 20
	minPassword   = 12
	maxPassword   = 72
	minLoginChars = 3
	maxLoginChars = 64
)

type Server struct {
	space *core.Space
	store *store.Store
	ui    fs.FS
	csp   string
	mux   *http.ServeMux
	log   *slog.Logger

	blobs        *files.Live
	builtin      files.Blobs
	openExternal func(url, region, bucket, access, secret string) (files.Blobs, error)
	moves        moves
	maxUpload    int64

	mirror *mirror.Syncer
	box    *secret.Box

	backups   *backup.Backup
	backupCtx context.Context

	hub *hub

	trustProxy bool
	loginFails *failures
	ipFails    *failures
	mcpRates   *rates
	guestRates *rates
	setupToken string
}

// New serves the API and the SPA from ui, a directory with the SvelteKit build
// (fallback page 200.html). ui may be nil.
func New(space *core.Space, st *store.Store, ui fs.FS, log *slog.Logger) (*Server, error) {
	setup, err := newToken()
	if err != nil {
		return nil, err
	}
	s := &Server{
		space: space, store: st, ui: ui, log: log, mux: http.NewServeMux(), hub: newHub(), openExternal: openS3,
		loginFails: newFailures(loginFailures, failWindow), ipFails: newFailures(ipFailures, failWindow),
		mcpRates: newRates(mcpRate, mcpBurst), guestRates: newRates(guestRate, guestBurst), setupToken: setup,
	}
	var hashes []string
	if ui != nil {
		if page, err := fs.ReadFile(ui, fallbackPage); err == nil {
			hashes = inlineScriptHashes(page)
		}
	}
	s.csp = "default-src 'self'; script-src 'self'" + strings.Join(hashes, "") +
		"; style-src 'self' 'unsafe-inline'; img-src 'self' https:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

	s.mux.HandleFunc("GET /api/v1/auth/state", s.authState)
	s.mux.HandleFunc("POST /api/v1/auth/register", s.register)
	s.mux.HandleFunc("POST /api/v1/auth/login", s.login)
	s.mux.HandleFunc("POST /api/v1/auth/logout", s.logout)
	s.mux.HandleFunc("GET /api/v1/pages", s.reader(s.listPages))
	s.mux.HandleFunc("GET /api/v1/pages/{id}", s.reader(s.getPage))
	s.mux.HandleFunc("GET /api/v1/pages/{id}/reasons", s.reader(s.getReasons))
	s.mux.HandleFunc("GET /api/v1/freshness", s.reader(s.outdated))
	s.mux.HandleFunc("GET /api/v1/search", s.reader(s.search))
	s.routesEdit()
	s.routesKeys()
	s.routesPeople()
	s.routesFiles()
	s.routesGit()
	s.routesStorage()
	s.routesBackups()
	s.routesTwoFactor()
	s.routesAudit()
	s.routesPublic()
	mcpH := s.mcpHandler()
	for _, m := range []string{"GET", "POST", "DELETE"} {
		s.mux.Handle(m+" /mcp", mcpH)
	}
	s.mux.HandleFunc("GET /api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not found")
	})
	s.mux.HandleFunc("GET /", s.serveUI)
	return s, nil
}

var inlineScript = regexp.MustCompile(`(?s)<script(?:\s[^>]*)?>(.*?)</script>`)

// inlineScriptHashes lets the SvelteKit bootstrap script through the CSP
// without allowing any other inline script.
func inlineScriptHashes(page []byte) []string {
	var res []string
	for _, m := range inlineScript.FindAllSubmatch(page, -1) {
		if len(strings.TrimSpace(string(m[1]))) == 0 {
			continue
		}
		sum := sha256.Sum256(m[1])
		res = append(res, " 'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'")
	}
	return res
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", s.csp)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "same-origin")
	// MCP clients follow their own protocol (a DELETE without a body, for one)
	// and do not use cookies, so the JSON check for the web API does not apply.
	if r.Method == http.MethodPost && r.URL.Path == uploadPath {
		if r.Header.Get("X-File-Name") == "" {
			writeError(w, http.StatusBadRequest, "X-File-Name header is required")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, s.maxUpload)
	} else if r.URL.Path == "/mcp" {
		r.Body = http.MaxBytesReader(w, r.Body, maxMCPBody)
	} else if r.Method != http.MethodGet && r.Method != http.MethodHead {
		mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if mt != "application/json" {
			writeError(w, http.StatusUnsupportedMediaType, "expected application/json")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) serveUI(w http.ResponseWriter, r *http.Request) {
	if s.ui == nil {
		http.Error(w, "web UI is not built: run `make ui`", http.StatusNotFound)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/")
	if name != "" {
		if st, err := fs.Stat(s.ui, name); err == nil && !st.IsDir() {
			if strings.HasPrefix(name, "_app/immutable/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else if strings.HasPrefix(name, "icons/") {
				w.Header().Set("Cache-Control", "public, max-age=86400")
			}
			http.ServeFileFS(w, r, s.ui, name)
			return
		}
	}
	page, err := fs.ReadFile(s.ui, fallbackPage)
	if err != nil {
		http.Error(w, "web UI is not built", http.StatusNotFound)
		return
	}
	if head := s.pageHead(r); head != "" {
		page = bytes.Replace(page, []byte("</head>"), []byte(head+"</head>"), 1)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(page)
}

// --- auth ---

type ctxKey struct{}

type userJSON struct {
	Login string `json:"login"`
	Role  string `json:"role"`
}

func (s *Server) currentUser(r *http.Request) (*store.User, error) {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return nil, nil
	}
	u, space, err := store.SessionUser(r.Context(), s.store.DB(), tokenHash(c.Value))
	if err != nil || u == nil || space != s.space.ID {
		return nil, err
	}
	return u, nil
}

// member wraps handlers for signed-in members. When the wiki requires
// two-factor sign-in, a member without it may only turn it on.
func (s *Server) member(h http.HandlerFunc) http.HandlerFunc {
	return s.signedIn(func(w http.ResponseWriter, r *http.Request) {
		due, err := s.due(r.Context(), userOf(r))
		if err != nil {
			s.fail(w, err)
			return
		}
		if due {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "turn on two-factor sign-in first", "reason": "2fa_required"})
			return
		}
		h(w, r)
	})
}

func (s *Server) signedIn(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, err := s.currentUser(r)
		if err != nil {
			s.fail(w, err)
			return
		}
		if u == nil {
			writeError(w, http.StatusUnauthorized, "login required")
			return
		}
		h(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, u)))
	}
}

func (s *Server) authState(w http.ResponseWriter, r *http.Request) {
	has, err := store.HasMembers(r.Context(), s.store.DB(), s.space.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	u, err := s.currentUser(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	open, err := s.public(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	res := map[string]any{"needs_setup": !has, "user": nil, "public": open}
	if u != nil {
		due, err := s.due(r.Context(), u)
		if err != nil {
			s.fail(w, err)
			return
		}
		res["user"] = map[string]any{"login": u.Login, "role": u.Role, "two_factor": u.TwoFactor}
		res["two_factor_due"] = due
	}
	writeJSON(w, http.StatusOK, res)
}

type credentials struct {
	Token    string `json:"token"`
	Login    string `json:"login"`
	Password string `json:"password"`
}

var (
	loginRe    = regexp.MustCompile(`^[\p{L}\p{N}._-]+$`)
	passwordRe = regexp.MustCompile(`^[ -~]+$`)
	specialRe  = regexp.MustCompile("[!-/:-@\\[-`{-~]")
)

func readCredentials(w http.ResponseWriter, r *http.Request) (*credentials, bool) {
	var c credentials
	if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return nil, false
	}
	c.Login = strings.TrimSpace(c.Login)
	return &c, true
}

// SetupPath is the one-time address where the first user signs up and
// becomes the admin; it changes on every start.
func (s *Server) SetupPath() string { return "/setup/" + s.setupToken }

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	if s.tooMany(w, r, "") {
		return
	}
	c, ok := readCredentials(w, r)
	if !ok {
		return
	}
	if subtle.ConstantTimeCompare([]byte(c.Token), []byte(s.setupToken)) != 1 {
		s.failed(r, "")
		writeError(w, http.StatusForbidden, "open the setup link from the server log")
		return
	}
	hash, ok := checkCredentials(w, c.Login, c.Password)
	if !ok {
		return
	}
	var u *store.User
	err := s.store.Tx(r.Context(), func(db store.DB) error {
		var err error
		u, err = store.RegisterFirstAdmin(r.Context(), db, s.space.ID, c.Login, hash)
		return err
	})
	switch {
	case errors.Is(err, store.ErrSpaceTaken):
		writeError(w, http.StatusForbidden, "sign-up is closed, ask an admin for an invite")
		return
	case errors.Is(err, store.ErrLoginTaken):
		writeError(w, http.StatusConflict, "login is taken")
		return
	case err != nil:
		s.fail(w, err)
		return
	}
	s.note(r, u.Login, "member.join", "", u.Role)
	if err := s.startSession(w, r, u); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": userJSON{u.Login, u.Role}})
}

// dummyHash keeps login timing the same for unknown logins.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("nitka-dummy-password"), bcrypt.DefaultCost)

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	c, ok := readCredentials(w, r)
	if !ok || s.tooMany(w, r, c.Login) {
		return
	}
	u, err := store.MemberByLogin(r.Context(), s.store.DB(), s.space.ID, c.Login)
	if err != nil {
		s.fail(w, err)
		return
	}
	hash := dummyHash
	if u != nil {
		hash = []byte(u.PasswordHash)
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(c.Password)) != nil || u == nil {
		s.failed(r, c.Login)
		writeError(w, http.StatusUnauthorized, "wrong login or password")
		return
	}
	s.signIn(w, r, u)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		if err := store.DeleteSession(r.Context(), s.store.DB(), tokenHash(c.Value)); err != nil {
			s.fail(w, err)
			return
		}
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Path: "/", MaxAge: -1, HttpOnly: true, Secure: secure(r), SameSite: http.SameSiteLaxMode})
	writeJSON(w, http.StatusOK, map[string]any{})
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, u *store.User) error {
	token, err := newToken()
	if err != nil {
		return err
	}
	expires := time.Now().Add(sessionTTL)
	if err := store.CreateSession(r.Context(), s.store.DB(), tokenHash(token), u.ID, s.space.ID, expires); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: token, Path: "/", Expires: expires,
		HttpOnly: true, Secure: secure(r), SameSite: http.SameSiteLaxMode,
	})
	return nil
}

// secure reports whether the browser reached us over HTTPS, directly or
// through a proxy. Plain HTTP is only for local use, where some browsers
// drop Secure cookies.
func secure(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// --- pages ---

func (s *Server) listPages(w http.ResponseWriter, r *http.Request) {
	s.sendList(w, r, false)
}

func (s *Server) outdated(w http.ResponseWriter, r *http.Request) {
	s.sendList(w, r, true)
}

// sendList hides from guests which pages have drafts.
func (s *Server) sendList(w http.ResponseWriter, r *http.Request, outdated bool) {
	ps, err := s.space.List(r.Context(), outdated)
	if err != nil {
		s.fail(w, err)
		return
	}
	if guest(r) {
		for i := range ps {
			ps[i].Draft = false
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"pages": ps})
}

func (s *Server) getPage(w http.ResponseWriter, r *http.Request) {
	v, err := s.space.View(r.Context(), r.PathValue("id"))
	if errors.Is(err, core.ErrNotFound) {
		writeError(w, http.StatusNotFound, "page not found")
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	if guest(r) {
		v.Draft = nil
	}
	cs, err := s.space.History(r.Context(), v.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	type edit struct {
		Author string `json:"author"`
		Time   int64  `json:"time"`
	}
	res := struct {
		*core.PageView
		Updated *edit `json:"updated"`
	}{PageView: v}
	for _, c := range cs {
		if !c.Technical {
			res.Updated = &edit{c.Author, c.Time}
			break
		}
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) getReasons(w http.ResponseWriter, r *http.Request) {
	rs, err := s.space.Reasons(r.Context(), r.PathValue("id"))
	if errors.Is(err, core.ErrNotFound) {
		writeError(w, http.StatusNotFound, "page not found")
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"reasons": rs})
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	hits, err := s.space.Search(r.Context(), q.Get("q"), q.Get("domain"))
	if err != nil {
		s.fail(w, err)
		return
	}
	if guest(r) {
		for i := range hits {
			hits[i].Draft = false
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"hits": hits})
}

// --- helpers ---

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	s.log.Error("request failed", "err", err)
	writeError(w, http.StatusInternalServerError, "internal error")
}
