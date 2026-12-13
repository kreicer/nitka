package server

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"html"
	"net/http"
	"strings"

	"nitka/internal/store"
)

const (
	guestRate  = 10 // requests a second per IP
	guestBurst = 100
)

func (s *Server) routesPublic() {
	s.mux.HandleFunc("GET /api/v1/settings/public", s.admin(s.publicState))
	s.mux.HandleFunc("POST /api/v1/settings/public", s.admin(s.setPublic))
	s.mux.HandleFunc("GET /robots.txt", s.robots)
	s.mux.HandleFunc("GET /sitemap.xml", s.sitemap)
}

func (s *Server) public(r *http.Request) (bool, error) {
	return store.PublicRead(r.Context(), s.store.DB(), s.space.ID)
}

// reader lets members in, and guests too while the wiki is open to everyone.
// A guest request has no user in its context.
func (s *Server) reader(h http.HandlerFunc) http.HandlerFunc {
	member := s.member(h)
	return func(w http.ResponseWriter, r *http.Request) {
		u, err := s.currentUser(r)
		if err != nil {
			s.fail(w, err)
			return
		}
		if u != nil {
			member(w, r)
			return
		}
		open, err := s.public(r)
		if err != nil {
			s.fail(w, err)
			return
		}
		if !open {
			writeError(w, http.StatusUnauthorized, "login required")
			return
		}
		if !s.guestRates.allow(s.clientIP(r)) {
			w.Header().Set("Retry-After", "1")
			writeError(w, http.StatusTooManyRequests, "too many requests")
			return
		}
		h(w, r)
	}
}

func guest(r *http.Request) bool {
	_, ok := r.Context().Value(ctxKey{}).(*store.User)
	return !ok
}

func (s *Server) publicState(w http.ResponseWriter, r *http.Request) {
	open, err := s.public(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"public": open})
}

func (s *Server) setPublic(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Public bool `json:"public"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := store.SetPublicRead(r.Context(), s.store.DB(), s.space.ID, in.Public); err != nil {
		s.fail(w, err)
		return
	}
	detail := "members"
	if in.Public {
		detail = "anyone"
	}
	s.note(r, "", "settings.public", "", detail)
	writeJSON(w, http.StatusOK, map[string]any{"public": in.Public})
}

func (s *Server) baseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || (s.trustProxy && r.Header.Get("X-Forwarded-Proto") == "https") {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func (s *Server) robots(w http.ResponseWriter, r *http.Request) {
	open, err := s.public(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if !open {
		fmt.Fprint(w, "User-agent: *\nDisallow: /\n")
		return
	}
	fmt.Fprintf(w, "User-agent: *\nDisallow: /api/\nDisallow: /mcp\nSitemap: %s/sitemap.xml\n", s.baseURL(r))
}

func (s *Server) sitemap(w http.ResponseWriter, r *http.Request) {
	open, err := s.public(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !open {
		http.NotFound(w, r)
		return
	}
	ps, err := s.space.List(r.Context(), false)
	if err != nil {
		s.fail(w, err)
		return
	}
	var b bytes.Buffer
	b.WriteString(xml.Header + `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
	base := s.baseURL(r)
	for _, p := range ps {
		if p.IsStub {
			continue
		}
		b.WriteString("<url><loc>")
		xml.EscapeText(&b, []byte(base+"/p/"+p.ID))
		b.WriteString("</loc></url>\n")
	}
	b.WriteString("</urlset>\n")
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Write(b.Bytes())
}

// pageHead is the title and description of a page for search engines and
// link previews, or "" when the wiki is not open to everyone.
func (s *Server) pageHead(r *http.Request) string {
	id, ok := strings.CutPrefix(r.URL.Path, "/p/")
	if !ok || id == "" || strings.Contains(id, "/") {
		return ""
	}
	if open, err := s.public(r); err != nil || !open {
		return ""
	}
	v, err := s.space.View(r.Context(), id)
	if err != nil {
		return ""
	}
	title, desc := html.EscapeString(v.Title+" — Nitka"), html.EscapeString(v.Summary)
	return fmt.Sprintf(`<title>%s</title><meta name="description" content="%s"><meta property="og:title" content="%s"><meta property="og:description" content="%s">`,
		title, desc, html.EscapeString(v.Title), desc)
}
