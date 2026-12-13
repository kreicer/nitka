package server

import (
	"io"
	"strings"
	"testing"
)

func TestPublicRead(t *testing.T) {
	e := newEnv(t)
	admin := e.client()
	e.do(admin, "POST", "/api/v1/auth/register", `{"token":"`+e.h.setupToken+`","login":"`+e.login+`","password":"secret-pass-1"}`)
	_, p := e.do(admin, "POST", "/api/v1/pages", `{"title":"Open page"}`)
	id, _ := p["id"].(string)
	if id == "" {
		t.Fatalf("create page %v", p)
	}
	_, src := e.do(admin, "GET", "/api/v1/pages/"+id+"/source", "")
	page := src["page"].(map[string]any)
	page["body"] = "Hello\n"
	if n, v := e.do(admin, "POST", "/api/v1/pages/"+id+"/save", js(map[string]any{"base_commit": src["commit"], "page": page})); n != 200 {
		t.Fatalf("save %d %v", n, v)
	}
	guest := e.client()

	if n, _ := e.do(guest, "GET", "/api/v1/pages", ""); n != 401 {
		t.Fatalf("a guest read a closed wiki: %d", n)
	}
	if body := get(t, e, "/robots.txt"); !strings.Contains(body, "Disallow: /\n") {
		t.Fatalf("robots of a closed wiki: %q", body)
	}
	if n, _ := e.do(guest, "POST", "/api/v1/settings/public", `{"public":true}`); n != 401 {
		t.Fatalf("a guest opened the wiki: %d", n)
	}
	if n, _ := e.do(admin, "POST", "/api/v1/settings/public", `{"public":true}`); n != 200 {
		t.Fatalf("open: %d", n)
	}

	if n, v := e.do(guest, "GET", "/api/v1/auth/state", ""); n != 200 || v["public"] != true || v["user"] != nil {
		t.Fatalf("state %d %v", n, v)
	}
	for _, path := range []string{"/api/v1/pages", "/api/v1/pages/" + id, "/api/v1/search?q=hello", "/api/v1/domains", "/api/v1/freshness"} {
		if n, v := e.do(guest, "GET", path, ""); n != 200 {
			t.Fatalf("guest %s: %d %v", path, n, v)
		}
	}
	for _, path := range []string{"/api/v1/pages/" + id + "/history", "/api/v1/members", "/api/v1/keys", "/api/v1/audit"} {
		if n, _ := e.do(guest, "GET", path, ""); n != 401 {
			t.Fatalf("guest %s: %d", path, n)
		}
	}
	if n, _ := e.do(guest, "POST", "/api/v1/pages", `{"title":"Nope"}`); n != 401 {
		t.Fatalf("a guest made a page: %d", n)
	}
	if body := get(t, e, "/sitemap.xml"); !strings.Contains(body, "/p/"+id+"</loc>") {
		t.Fatalf("sitemap %q", body)
	}
	if body := get(t, e, "/robots.txt"); !strings.Contains(body, "Sitemap: ") {
		t.Fatalf("robots of an open wiki: %q", body)
	}
}

func get(t *testing.T, e *env, path string) string {
	t.Helper()
	res, err := e.srv.Client().Get(e.srv.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return string(b)
}
