package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// newAgent signs the first user up and connects an agent with a key that
// may write (or only read).
func newAgent(t *testing.T, canWrite bool) (*env, *mcp.ClientSession, func(path, body string) (int, map[string]any)) {
	e := newEnv(t)
	c := e.client()
	if code, v := e.do(c, "POST", "/api/v1/auth/register", `{"token":"`+e.h.setupToken+`","login":"`+e.login+`","password":"secret-pass-1"}`); code != 200 {
		t.Fatalf("register %d %v", code, v)
	}
	code, v := e.do(c, "POST", "/api/v1/keys", js(map[string]any{"name": "Cursor on laptop", "can_write": canWrite}))
	if code != 200 {
		t.Fatalf("create key %d %v", code, v)
	}
	cs, err := e.mcpSession(v["token"].(string))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	web := func(path, body string) (int, map[string]any) {
		method := "GET"
		if body != "" {
			method = "POST"
		}
		return e.do(c, method, "/api/v1"+path, body)
	}
	return e, cs, web
}

func callTool(t *testing.T, cs *mcp.ClientSession, name string, args any) (map[string]any, string) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		var msg []string
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				msg = append(msg, tc.Text)
			}
		}
		return nil, strings.Join(msg, " ")
	}
	raw, _ := json.Marshal(res.StructuredContent)
	var out map[string]any
	json.Unmarshal(raw, &out)
	return out, ""
}

func mustTool(t *testing.T, cs *mcp.ClientSession, name string, args any) map[string]any {
	t.Helper()
	out, msg := callTool(t, cs, name, args)
	if msg != "" {
		t.Fatalf("%s: %s", name, msg)
	}
	return out
}

func toolNames(t *testing.T, cs *mcp.ClientSession) string {
	t.Helper()
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range tools.Tools {
		names = append(names, tl.Name)
	}
	return strings.Join(names, ",")
}

func TestReadKeyCannotWrite(t *testing.T) {
	_, cs, web := newAgent(t, false)
	if got := toolNames(t, cs); got != "list_outdated,list_people,read_page,search" {
		t.Fatalf("tools of a read key: %s", got)
	}
	_, v := web("/keys", "")
	if v["keys"].([]any)[0].(map[string]any)["can_write"] != false {
		t.Fatalf("keys: %v", v)
	}
}

func TestAgentDraftsThenPublishes(t *testing.T) {
	e, cs, web := newAgent(t, true)
	names := toolNames(t, cs)
	for _, want := range []string{"create_page", "create_stub", "update_page", "publish_draft", "discard_draft", "mark_reviewed", "list_domains", "page_history", "restore_version", "upload_file"} {
		if !strings.Contains(names, want) {
			t.Fatalf("no %s in %s", want, names)
		}
	}

	// A new page: the title is there at once, the text waits in the draft.
	out := mustTool(t, cs, "create_page", map[string]any{"title": "VPN", "domain": "infra", "text": "Подключитесь к vpn1.\n", "summary": "Как подключиться."})
	id := out["id"].(string)
	if out["published"] != false || !strings.HasSuffix(out["url"].(string), "/p/"+id) {
		t.Fatalf("create_page: %v", out)
	}
	page := mustTool(t, cs, "read_page", map[string]any{"id": id})
	draft, _ := page["draft"].(map[string]any)
	if page["text"] != "" || draft == nil || draft["text"] != "Подключитесь к vpn1.\n" || draft["in_browser"] != false || draft["by"] != e.login {
		t.Fatalf("read_page of a drafted page: %v", page)
	}
	_, src := web("/pages/"+id+"/source", "")
	if d, _ := src["draft"].(map[string]any); d == nil || d["content"].(map[string]any)["body"] != "Подключитесь к vpn1.\n" {
		t.Fatalf("the browser does not see the draft: %v", src)
	} else if c := d["content"].(map[string]any); c["answers"] == nil || c["depends_on"] == nil {
		t.Fatalf("the draft has null lists, the browser cannot send them back: %v", c)
	}

	// More changes go into the same draft; omitted fields stay.
	mustTool(t, cs, "update_page", map[string]any{"id": id, "version": page["version"], "text": "Подключитесь к vpn2.\n"})
	page = mustTool(t, cs, "read_page", map[string]any{"id": id})
	if d := page["draft"].(map[string]any); d["text"] != "Подключитесь к vpn2.\n" || d["summary"] != "Как подключиться." {
		t.Fatalf("draft after update: %v", d)
	}

	out = mustTool(t, cs, "publish_draft", map[string]any{"id": id})
	if out["published"] != true || out["version"] == "" {
		t.Fatalf("publish_draft: %v", out)
	}
	page = mustTool(t, cs, "read_page", map[string]any{"id": id})
	if page["text"] != "Подключитесь к vpn2.\n" || page["summary"] != "Как подключиться." || page["draft"] != nil {
		t.Fatalf("after publish: %v", page)
	}
	if _, msg := callTool(t, cs, "publish_draft", map[string]any{"id": id}); !strings.Contains(msg, "no draft") {
		t.Fatalf("publish without a draft: %q", msg)
	}

	// Publishing right away, and the history names the agent.
	out = mustTool(t, cs, "update_page", map[string]any{"id": id, "version": page["version"], "text": "Подключитесь к vpn3.\n", "publish": true})
	if out["published"] != true {
		t.Fatalf("update_page publish: %v", out)
	}
	hist := mustTool(t, cs, "page_history", map[string]any{"id": id})
	vs := hist["versions"].([]any)
	last := vs[0].(map[string]any)
	if last["author"] != e.login || last["agent"] != "Cursor on laptop" || !strings.Contains(last["what"].(string), "Edited") {
		t.Fatalf("history: %v", vs)
	}
	_, h := web("/pages/"+id+"/history", "")
	if h["commits"].([]any)[0].(map[string]any)["agent"] != "Cursor on laptop" {
		t.Fatalf("web history: %v", h)
	}

	// Restore the first published text.
	var first string
	for _, v := range vs {
		if strings.Contains(v.(map[string]any)["what"].(string), "Edited") {
			first = v.(map[string]any)["version"].(string)
		}
	}
	mustTool(t, cs, "restore_version", map[string]any{"id": id, "version": first})
	if page = mustTool(t, cs, "read_page", map[string]any{"id": id}); page["text"] != "Подключитесь к vpn2.\n" {
		t.Fatalf("after restore: %v", page["text"])
	}

	out = mustTool(t, cs, "list_domains", map[string]any{})
	if mustJSON(out) != `{"domains":[{"name":"infra","pages":1}]}` {
		t.Fatalf("list_domains: %v", out)
	}
}

func TestAgentEditConflictsAndBrowserDrafts(t *testing.T) {
	e, cs, web := newAgent(t, true)
	out := mustTool(t, cs, "create_page", map[string]any{"title": "Сеть", "text": "Подсеть 10.0.0.0/16.\n", "publish": true})
	id := out["id"].(string)
	old := mustTool(t, cs, "read_page", map[string]any{"id": id})["version"]

	// Someone changes the same line in the browser.
	_, src := web("/pages/"+id+"/source", "")
	pg := src["page"].(map[string]any)
	pg["body"] = "Подсеть 10.1.0.0/16.\n"
	if code, v := web("/pages/"+id+"/save", js(map[string]any{"base_commit": src["commit"], "page": pg})); code != 200 {
		t.Fatalf("browser save %d %v", code, v)
	}
	_, msg := callTool(t, cs, "update_page", map[string]any{"id": id, "version": old, "text": "Подсеть 10.2.0.0/16.\n", "publish": true})
	if !strings.Contains(msg, "read it again") {
		t.Fatalf("conflict: %q", msg)
	}
	if _, msg := callTool(t, cs, "update_page", map[string]any{"id": id, "version": "nope", "text": "x"}); !strings.Contains(msg, "version is required") {
		t.Fatalf("bad version: %q", msg)
	}

	// A draft that people edit in the browser is theirs.
	_, src = web("/pages/"+id+"/source", "")
	if code, v := web("/pages/"+id+"/draft/update", js(map[string]any{"gen": "", "base_commit": src["commit"], "update": []byte("yjs")})); code != 200 {
		t.Fatalf("browser draft %d %v", code, v)
	}
	cur := mustTool(t, cs, "read_page", map[string]any{"id": id})
	if cur["draft"].(map[string]any)["in_browser"] != true {
		t.Fatalf("browser draft not shown: %v", cur["draft"])
	}
	for tool, args := range map[string]map[string]any{
		"update_page":   {"id": id, "version": cur["version"], "text": "Новое.\n"},
		"publish_draft": {"id": id},
		"discard_draft": {"id": id},
	} {
		_, msg := callTool(t, cs, tool, args)
		if !strings.Contains(msg, "in the browser") {
			t.Fatalf("%s over a browser draft: %q", tool, msg)
		}
	}
	if _, msg := callTool(t, cs, "restore_version", map[string]any{"id": id, "version": old}); !strings.Contains(msg, "draft") {
		t.Fatalf("restore over a draft: %q", msg)
	}
	web("/pages/"+id+"/draft/discard", "{}")

	// A browser that opened the page before the agent wrote a draft loads it
	// first instead of writing over it.
	_, src = web("/pages/"+id+"/source", "")
	mustTool(t, cs, "update_page", map[string]any{"id": id, "version": cur["version"], "text": "От агента.\n"})
	if code, _ := web("/pages/"+id+"/draft/update", js(map[string]any{"gen": "", "base_commit": src["commit"], "update": []byte("yjs")})); code != 409 {
		t.Fatalf("browser wrote over an agent draft: %d", code)
	}
	mustTool(t, cs, "discard_draft", map[string]any{"id": id})
	if p := mustTool(t, cs, "read_page", map[string]any{"id": id}); p["draft"] != nil || p["text"] != "Подсеть 10.1.0.0/16.\n" {
		t.Fatalf("after discard: %v", p)
	}
	_ = e
}

func TestAgentStubsReviewsAndFiles(t *testing.T) {
	e, cs, _ := newAgent(t, true)
	dep := mustTool(t, cs, "create_stub", map[string]any{"title": "Адреса", "domain": "infra"})["id"].(string)
	out := mustTool(t, cs, "create_page", map[string]any{"title": "VPN", "text": "vpn1\n", "depends_on": []string{dep}, "publish": true})
	id := out["id"].(string)
	d := mustTool(t, cs, "read_page", map[string]any{"id": dep})
	mustTool(t, cs, "update_page", map[string]any{"id": dep, "version": d["version"], "text": "vpn1.example.com\n", "publish": true})
	if p := mustTool(t, cs, "read_page", map[string]any{"id": id}); p["freshness"] != "possibly_outdated" {
		t.Fatalf("not outdated: %v", p["freshness"])
	}
	mustTool(t, cs, "mark_reviewed", map[string]any{"id": id, "dependency": dep})
	if p := mustTool(t, cs, "read_page", map[string]any{"id": id}); p["freshness"] != "current" {
		t.Fatalf("still outdated: %v", p["freshness"])
	}
	if _, msg := callTool(t, cs, "mark_reviewed", map[string]any{"id": dep, "dependency": id}); !strings.Contains(msg, "does not rely") {
		t.Fatalf("review of a page it does not rely on: %q", msg)
	}

	data := base64.StdEncoding.EncodeToString(png)
	up := mustTool(t, cs, "upload_file", map[string]any{"name": "scheme.png", "data": data})
	if !strings.HasPrefix(up["markdown"].(string), "![scheme.png](/files/") {
		t.Fatalf("upload_file: %v", up)
	}
	if _, msg := callTool(t, cs, "upload_file", map[string]any{"name": "run.exe", "data": data}); !strings.Contains(msg, "not allowed") {
		t.Fatalf("exe: %q", msg)
	}
	big := base64.StdEncoding.EncodeToString(make([]byte, maxAgentFile+1))
	if _, msg := callTool(t, cs, "upload_file", map[string]any{"name": "a.txt", "data": big}); !strings.Contains(msg, "1 MB") {
		t.Fatalf("big file: %q", msg)
	}
	_ = e
}
