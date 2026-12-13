package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"nitka/internal/core"
	"nitka/internal/files"
	"nitka/internal/gitrepo"
	"nitka/internal/page"
	"nitka/internal/secret"
	"nitka/internal/store"
)

type env struct {
	t     *testing.T
	space *core.Space
	srv   *httptest.Server
	h     *Server
	login string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	dbURL := os.Getenv("NITKA_TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("NITKA_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	dir := t.TempDir()
	repo, err := gitrepo.Init(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	sp, err := st.EnsureSpace(ctx, t.Name()+"-"+page.NewID(), dir)
	if err != nil {
		t.Fatal(err)
	}
	space := &core.Space{ID: sp.ID, Repo: repo, Store: st, System: gitrepo.Identity{Name: "nitka", Email: "n@n"}}
	ui := fstest.MapFS{
		"200.html":              {Data: []byte("<html><script>boot()</script></html>")},
		"_app/immutable/app.js": {Data: []byte("console.log(1)")},
	}
	h, err := New(space, st, ui, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	h.SetFiles(files.Dir(t.TempDir()), 1<<20)
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	h.SetBox(box)
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	return &env{t: t, space: space, srv: srv, h: h, login: "u" + strings.ToLower(page.NewID())}
}

func (e *env) client() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Transport: e.srv.Client().Transport, Jar: jar}
}

func (e *env) do(c *http.Client, method, path, body string) (int, map[string]any) {
	e.t.Helper()
	req, _ := http.NewRequest(method, e.srv.URL+path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	var v map[string]any
	json.NewDecoder(resp.Body).Decode(&v)
	return resp.StatusCode, v
}

func TestFirstUserBecomesAdminThenRegistrationCloses(t *testing.T) {
	e := newEnv(t)
	admin := e.client()

	if code, v := e.do(admin, "GET", "/api/v1/auth/state", ""); code != 200 || v["needs_setup"] != true {
		t.Fatalf("state %d %v", code, v)
	}
	if code, _ := e.do(admin, "GET", "/api/v1/pages", ""); code != 401 {
		t.Fatalf("pages without session: %d", code)
	}
	code, v := e.do(admin, "POST", "/api/v1/auth/register", `{"token":"`+e.h.setupToken+`","login":"`+e.login+`","password":"secret-pass-1"}`)
	if code != 200 || v["user"].(map[string]any)["role"] != "admin" {
		t.Fatalf("register %d %v", code, v)
	}
	if code, _ := e.do(admin, "GET", "/api/v1/pages", ""); code != 200 {
		t.Fatalf("pages with session: %d", code)
	}

	other := e.client()
	if code, _ := e.do(other, "POST", "/api/v1/auth/register", `{"token":"`+e.h.setupToken+`","login":"m`+e.login+`","password":"secret-pass-1"}`); code != 403 {
		t.Fatalf("second register: %d", code)
	}
	if code, _ := e.do(other, "POST", "/api/v1/auth/login", `{"login":"`+e.login+`","password":"wrong-pass"}`); code != 401 {
		t.Fatalf("wrong password: %d", code)
	}
	if code, _ := e.do(other, "POST", "/api/v1/auth/login", `{"login":"`+e.login+`","password":"secret-pass-1"}`); code != 200 {
		t.Fatalf("login: %d", code)
	}
	if code, _ := e.do(other, "POST", "/api/v1/auth/logout", `{}`); code != 200 {
		t.Fatalf("logout: %d", code)
	}
	if code, _ := e.do(other, "GET", "/api/v1/pages", ""); code != 401 {
		t.Fatalf("pages after logout: %d", code)
	}
}

func TestMutationsRequireJSON(t *testing.T) {
	e := newEnv(t)
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/v1/auth/register", strings.NewReader("login=a&password=b"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := e.client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("form post: %d", resp.StatusCode)
	}
}

func TestSecurityHeadersAndSPA(t *testing.T) {
	e := newEnv(t)
	resp, err := e.client().Get(e.srv.URL + "/p/ANYTHING")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(body), "boot()") {
		t.Fatalf("fallback not served: %s", body)
	}
	csp := resp.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "'sha256-") || strings.Contains(csp, "unsafe-inline' 'sha") || strings.Contains(csp, "script-src 'self' 'unsafe-inline'") {
		t.Fatalf("csp %q", csp)
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("no nosniff")
	}
	resp, _ = e.client().Get(e.srv.URL + "/_app/immutable/app.js")
	resp.Body.Close()
	if !strings.Contains(resp.Header.Get("Cache-Control"), "immutable") {
		t.Fatalf("asset cache %q", resp.Header.Get("Cache-Control"))
	}
}

func TestReadSearchAndReasons(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c := e.client()
	if code, v := e.do(c, "POST", "/api/v1/auth/register", `{"token":"`+e.h.setupToken+`","login":"`+e.login+`","password":"secret-pass-1"}`); code != 200 {
		t.Fatalf("register %d %v", code, v)
	}

	b, err := e.space.Create(ctx, "anna", core.NewPage{Title: "Адреса серверов", Domain: "infra", Body: "Основной сервер vpn1.example.com.\n"})
	if err != nil {
		t.Fatal(err)
	}
	a, err := e.space.Create(ctx, "anna", core.NewPage{Title: "Как подключиться к VPN", Domain: "infra",
		Body: "## Шаги\n\nПодключитесь к адресу из списка.\n\n<script>alert(1)</script>\n", DependsOn: []string{b}})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.space.Update(ctx, "bob", b, "edit", func(_ string, p *page.Page) error {
		p.Body = "Основной сервер vpn2.example.com.\n"
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	code, v := e.do(c, "GET", "/api/v1/pages/"+a, "")
	if code != 200 || v["freshness"] != page.PossiblyOutdated || strings.Contains(v["html"].(string), "<script>") {
		t.Fatalf("page %d %v", code, v)
	}
	if deps := v["depends_on"].([]any); deps[0].(map[string]any)["title"] != "Адреса серверов" {
		t.Fatalf("deps %v", deps)
	}
	_, vb := e.do(c, "GET", "/api/v1/pages/"+b, "")
	if ds := vb["dependents"].([]any); len(ds) != 1 || ds[0].(map[string]any)["id"] != a {
		t.Fatalf("dependents %v", ds)
	}

	_, r := e.do(c, "GET", "/api/v1/pages/"+a+"/reasons", "")
	diff := r["reasons"].([]any)[0].(map[string]any)["diff_html"].(string)
	if !strings.Contains(diff, "<del>") || !strings.Contains(diff, "<ins>") {
		t.Fatalf("diff %q", diff)
	}

	for _, q := range []string{"подключ", "VPN", "основной сервер", "vpn2", "Адрса"} {
		_, s := e.do(c, "GET", "/api/v1/search?q="+url.QueryEscape(q), "")
		if len(s["hits"].([]any)) == 0 {
			t.Errorf("no hits for %q", q)
		}
	}
	_, s := e.do(c, "GET", "/api/v1/search?q=VPN&domain=other", "")
	if len(s["hits"].([]any)) != 0 {
		t.Errorf("domain filter ignored")
	}
	_, o := e.do(c, "GET", "/api/v1/freshness", "")
	if ps := o["pages"].([]any); len(ps) != 1 || ps[0].(map[string]any)["id"] != a {
		t.Fatalf("outdated %v", ps)
	}
}
