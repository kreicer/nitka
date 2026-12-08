package server

import (
	"encoding/json"
	"testing"
)

func js(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestWebEditFlow(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	e.do(c, "POST", "/api/v1/auth/register", `{"token":"`+e.h.setupToken+`","login":"`+e.login+`","password":"secret-pass-1"}`)

	code, v := e.do(c, "POST", "/api/v1/pages", `{"title":"Адреса серверов","domain":"infra"}`)
	if code != 200 {
		t.Fatalf("create %d %v", code, v)
	}
	b := v["id"].(string)
	_, v = e.do(c, "POST", "/api/v1/pages", `{"title":"VPN","domain":"infra"}`)
	a := v["id"].(string)

	source := func(id string) (string, map[string]any, map[string]any) {
		_, s := e.do(c, "GET", "/api/v1/pages/"+id+"/source", "")
		conflict, _ := s["conflict"].(map[string]any)
		return s["commit"].(string), s["page"].(map[string]any), conflict
	}
	save := func(id, base string, p map[string]any) (int, map[string]any) {
		return e.do(c, "POST", "/api/v1/pages/"+id+"/save", js(map[string]any{"base_commit": base, "page": p}))
	}

	base, pb, _ := source(b)
	pb["body"] = "Серверы:\n\n* vpn1\n* vpn2\n"
	if code, v := save(b, base, pb); code != 200 || v["unchanged"] != false {
		t.Fatalf("save body %d %v", code, v)
	}

	base, pa, _ := source(a)
	pa["body"] = "Подключитесь к серверу.\n"
	pa["depends_on"] = []string{b}
	pa["summary"] = "Как подключиться"
	if code, v := save(a, base, pa); code != 200 {
		t.Fatalf("save deps %d %v", code, v)
	}

	base, pb, _ = source(b)
	pb["body"] = "Серверы:\n\n- vpn1\n- vpn2\n"
	if code, v := save(b, base, pb); code != 200 || v["unchanged"] != true {
		t.Fatalf("formatting-only save must not commit: %d %v", code, v)
	}

	// Two editors change the same line: the second gets a conflict.
	base, pb, _ = source(b)
	mine := map[string]any{}
	for k, val := range pb {
		mine[k] = val
	}
	pb["body"] = "Серверы:\n\n- vpn3\n- vpn2\n"
	if code, _ := save(b, base, pb); code != 200 {
		t.Fatal("first save failed")
	}
	mine["body"] = "Серверы:\n\n- vpn4\n- vpn2\n"
	code, v = save(b, base, mine)
	if code != 409 || v["conflict"].(map[string]any)["body"] != true {
		t.Fatalf("expected conflict: %d %v", code, v)
	}
	_, _, conflict := source(b)
	if conflict == nil || conflict["ours"].(map[string]any)["body"] != mine["body"] {
		t.Fatalf("conflict not stored: %v", conflict)
	}
	if code, _ := save(b, conflict["theirs_commit"].(string), mine); code != 200 {
		t.Fatal("keeping my version failed")
	}
	if _, _, conflict := source(b); conflict != nil {
		t.Fatal("conflict not cleared")
	}

	// B changed after A reviewed it: A is marked.
	_, pv := e.do(c, "GET", "/api/v1/pages/"+a, "")
	if pv["freshness"] != "possibly_outdated" {
		t.Fatalf("A not marked: %v", pv["freshness"])
	}
	if code, v := e.do(c, "POST", "/api/v1/pages/"+a+"/ack", js(map[string]string{"dep": b})); code != 200 {
		t.Fatalf("ack %d %v", code, v)
	}
	_, pv = e.do(c, "GET", "/api/v1/pages/"+a, "")
	if pv["freshness"] != "current" {
		t.Fatalf("ack did not clear: %v", pv["freshness"])
	}

	_, h := e.do(c, "GET", "/api/v1/pages/"+b+"/history", "")
	commits := h["commits"].([]any)
	if len(commits) < 4 {
		t.Fatalf("history %v", commits)
	}
	last := commits[0].(map[string]any)["hash"].(string)
	_, ch := e.do(c, "GET", "/api/v1/pages/"+b+"/changes/"+last, "")
	if ch["diff_html"] == "" {
		t.Fatalf("change %v", ch)
	}

	if code, _ := e.do(c, "POST", "/api/v1/pages/"+b+"/delete", `{}`); code != 200 {
		t.Fatal("delete failed")
	}
	if code, _ := e.do(c, "GET", "/api/v1/pages/"+b, ""); code != 404 {
		t.Fatal("deleted page still there")
	}
	_, pv = e.do(c, "GET", "/api/v1/pages/"+a, "")
	if pv["depends_on"].([]any)[0].(map[string]any)["state"] != "deleted" {
		t.Fatalf("A after delete: %v", pv["depends_on"])
	}
}

func TestRestoreVersion(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	e.do(c, "POST", "/api/v1/auth/register", `{"token":"`+e.h.setupToken+`","login":"`+e.login+`","password":"secret-pass-1"}`)
	_, v := e.do(c, "POST", "/api/v1/pages", `{"title":"VPN","domain":"infra"}`)
	id := v["id"].(string)

	save := func(title, body string) {
		t.Helper()
		_, s := e.do(c, "GET", "/api/v1/pages/"+id+"/source", "")
		p := s["page"].(map[string]any)
		p["title"], p["body"] = title, body
		if code, v := e.do(c, "POST", "/api/v1/pages/"+id+"/save", js(map[string]any{"base_commit": s["commit"], "page": p})); code != 200 {
			t.Fatalf("save %d %v", code, v)
		}
	}
	gone := "/files/0b7c1f9e-1111-4222-8333-944455556666"
	save("VPN", "First text.\n\n![shot]("+gone+")\n")
	save("VPN setup", "Second text.\n")

	_, h := e.do(c, "GET", "/api/v1/pages/"+id+"/history", "")
	commits := h["commits"].([]any)
	old := commits[1].(map[string]any)["hash"].(string)

	code, v := e.do(c, "GET", "/api/v1/pages/"+id+"/restore/"+old, "")
	plan, _ := v["plan"].(map[string]any)
	// The draft the new page started with was never published.
	if code != 200 || plan["missing_files"] != 1.0 || v["draft"] != true {
		t.Fatalf("plan %d %v", code, v)
	}
	if code, v := e.do(c, "POST", "/api/v1/pages/"+id+"/restore", js(map[string]any{"commit": old})); code != 200 || v["unchanged"] != false {
		t.Fatalf("restore %d %v", code, v)
	}
	_, s := e.do(c, "GET", "/api/v1/pages/"+id+"/source", "")
	p := s["page"].(map[string]any)
	if p["title"] != "VPN" || p["body"] != "First text.\n" {
		t.Fatalf("restored page: %v", p)
	}
	if s["draft"] != nil {
		t.Fatalf("the draft must be discarded: %v", s["draft"])
	}
	_, h = e.do(c, "GET", "/api/v1/pages/"+id+"/history", "")
	if subj := h["commits"].([]any)[0].(map[string]any)["subject"].(string); subj[:len("Restored page")] != "Restored page" {
		t.Fatalf("history: %v", subj)
	}
	if code, _ := e.do(c, "GET", "/api/v1/pages/"+id+"/restore/deadbeef", ""); code != 400 {
		t.Fatalf("unknown version: %d", code)
	}
}
