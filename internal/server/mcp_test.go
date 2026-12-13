package server

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitka/internal/core"
	"nitka/internal/page"
)

type bearer struct {
	token string
	next  http.RoundTripper
}

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return b.next.RoundTrip(r)
}

func (e *env) mcpSession(token string) (*mcp.ClientSession, error) {
	hc := &http.Client{Transport: bearer{token, e.srv.Client().Transport}}
	c := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil)
	return c.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint: e.srv.URL + "/mcp", HTTPClient: hc, DisableStandaloneSSE: true, MaxRetries: -1,
	}, nil)
}

func TestMCPReadsWithKeyAndWarnsAboutOutdatedPages(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	web := e.client()
	if code, v := e.do(web, "POST", "/api/v1/auth/register", `{"token":"`+e.h.setupToken+`","login":"`+e.login+`","password":"secret-pass-1"}`); code != 200 {
		t.Fatalf("register %d %v", code, v)
	}
	c, err := e.space.Create(ctx, e.login, core.NewPage{Title: "Сеть", Domain: "infra", Body: "Подсеть 10.0.0.0/16.\n"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := e.space.Create(ctx, e.login, core.NewPage{Title: "Адреса серверов", Domain: "infra", Body: "vpn1.example.com\n", DependsOn: []string{c}})
	if err != nil {
		t.Fatal(err)
	}
	a, err := e.space.Create(ctx, e.login, core.NewPage{Title: "VPN", Domain: "infra", Body: "Подключитесь к vpn-адресу.\n", DependsOn: []string{b}})
	if err != nil {
		t.Fatal(err)
	}
	for id, body := range map[string]string{c: "Подсеть 10.1.0.0/16.\n", b: "vpn2.example.com\n"} {
		if err := e.space.Update(ctx, e.login, id, "edit", func(_ string, p *page.Page) error { p.Body = body; return nil }); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := e.mcpSession("nitka_wrong"); err == nil {
		t.Fatal("connected with a wrong key")
	}
	code, v := e.do(web, "POST", "/api/v1/keys", `{"name":"Cursor"}`)
	if code != 200 {
		t.Fatalf("create key %d %v", code, v)
	}
	token := v["token"].(string)
	keyID := v["key"].(map[string]any)["id"].(float64)

	cs, err := e.mcpSession(token)
	if err != nil {
		t.Fatal(err)
	}
	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range tools.Tools {
		names = append(names, tl.Name)
	}
	if strings.Join(names, ",") != "list_outdated,list_people,read_page,search" {
		t.Fatalf("tools %v", names)
	}

	call := func(name string, args any) map[string]any {
		t.Helper()
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError {
			t.Fatalf("%s: %v", name, res.Content)
		}
		raw, _ := json.Marshal(res.StructuredContent)
		var out map[string]any
		json.Unmarshal(raw, &out)
		return out
	}

	found := call("search", map[string]any{"query": "vpn"})
	if !strings.Contains(mustJSON(found), `"id":"`+a+`"`) || !strings.Contains(mustJSON(found), "possibly_outdated") {
		t.Fatalf("search: %v", found)
	}
	got := call("read_page", map[string]any{"id": a})
	js := mustJSON(got)
	for _, want := range []string{"may be out of date", "vpn[-1-]{+2+}.example.com", `"url":"` + e.srv.URL + "/p/" + a, `It relies on \"Адреса серверов\", which is itself possibly out of date`} {
		if !strings.Contains(js, want) {
			t.Fatalf("read_page lacks %q: %s", want, js)
		}
	}
	if out := mustJSON(call("list_outdated", map[string]any{})); !strings.Contains(out, a) || !strings.Contains(out, "Адреса серверов (changed)") {
		t.Fatalf("list_outdated: %s", out)
	}
	if code, v := e.do(web, "POST", "/api/v1/account/profile", `{"name":" Анна Петрова ","job":"DevOps","about":"Сети и VPN"}`); code != 200 {
		t.Fatalf("profile %d %v", code, v)
	}
	if out := mustJSON(call("list_people", map[string]any{})); !strings.Contains(out, `"name":"Анна Петрова"`) || !strings.Contains(out, `"job":"DevOps"`) || !strings.Contains(out, `"about":"Сети и VPN"`) {
		t.Fatalf("list_people: %s", out)
	}
	cs.Close()

	// A key made without a name gets one; it can be renamed, but not to a taken name.
	code, v = e.do(web, "POST", "/api/v1/keys", `{}`)
	other := v["key"].(map[string]any)
	if code != 200 || !regexp.MustCompile(`^key-[a-z2-7]{4}$`).MatchString(other["name"].(string)) {
		t.Fatalf("key without a name %d %v", code, v)
	}
	otherPath := "/api/v1/keys/" + jsonNumber(other["id"].(float64))
	if code, _ := e.do(web, "POST", otherPath+"/rename", `{"name":"Cursor"}`); code != 409 {
		t.Fatalf("rename to a taken name %d", code)
	}
	if code, _ := e.do(web, "POST", otherPath+"/rename", `{"name":"Claude"}`); code != 200 {
		t.Fatalf("rename %d", code)
	}

	// Rotating keeps the key and replaces its token.
	code, v = e.do(web, "POST", "/api/v1/keys/"+jsonNumber(keyID)+"/rotate", `{}`)
	if code != 200 || v["key"].(map[string]any)["name"] != "Cursor" || v["token"] == token {
		t.Fatalf("rotate %d %v", code, v)
	}
	if _, err := e.mcpSession(token); err == nil {
		t.Fatal("the old token works after rotation")
	}
	token = v["token"].(string)
	if cs, err := e.mcpSession(token); err != nil {
		t.Fatalf("the new token: %v", err)
	} else {
		cs.Close()
	}

	if code, _ := e.do(web, "POST", "/api/v1/keys/"+jsonNumber(keyID)+"/delete", `{}`); code != 200 {
		t.Fatalf("revoke %d", code)
	}
	if _, err := e.mcpSession(token); err == nil {
		t.Fatal("revoked key still works")
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func jsonNumber(f float64) string {
	b, _ := json.Marshal(int64(f))
	return string(b)
}
