package server

import (
	"bufio"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

// The shared draft over HTTP. The server keeps Yjs updates as opaque bytes,
// so the test sends any bytes.
func TestSharedDraftHTTP(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	e.do(c, "POST", "/api/v1/auth/register", `{"token":"`+e.h.setupToken+`","login":"`+e.login+`","password":"secret-pass-1"}`)

	_, v := e.do(c, "POST", "/api/v1/pages", `{"title":"Черновик","domain":"infra"}`)
	id := v["id"].(string)
	source := func() (string, map[string]any) {
		_, s := e.do(c, "GET", "/api/v1/pages/"+id+"/source", "")
		d, _ := s["draft"].(map[string]any)
		return s["commit"].(string), d
	}
	update := func(gen, base, data string) (int, map[string]any) {
		return e.do(c, "POST", "/api/v1/pages/"+id+"/draft/update",
			js(map[string]any{"gen": gen, "base_commit": base, "update": []byte(data)}))
	}

	// A new page is a draft from the start.
	commit, d := source()
	if d == nil || d["base_commit"] != commit || len(d["updates"].([]any)) != 0 {
		t.Fatalf("new page must have an empty draft: %v", d)
	}
	gen := d["gen"].(string)
	if _, list := e.do(c, "GET", "/api/v1/pages", ""); !list["pages"].([]any)[0].(map[string]any)["draft"].(bool) {
		t.Fatalf("the list must mark the draft: %v", list)
	}

	events := e.events(c, id)

	code, v := update(gen, commit, "one")
	if code != 200 || v["gen"] != gen || v["seq"] == nil {
		t.Fatalf("update: %d %v", code, v)
	}
	ev := events.next(t)
	if ev["type"] != "update" || ev["gen"] != gen || ev["by"] != e.login {
		t.Fatalf("event: %v", ev)
	}
	// A browser without the draft joins it when it started on the same commit.
	if code, v := update("", commit, "two"); code != 200 || v["gen"] != gen {
		t.Fatalf("join: %d %v", code, v)
	}
	events.next(t)
	if code, _ := update("", "other-commit", "x"); code != 409 {
		t.Fatalf("a draft of another commit must be refused: %d", code)
	}
	_, d = source()
	if got := d["updates"].([]any); len(got) != 2 {
		t.Fatalf("log: %v", got)
	}
	seq := d["seq"].(float64)

	// Publishing while someone else already wrote more keeps the newer part.
	update(gen, commit, "three")
	events.next(t)
	page := map[string]any{"title": "Черновик", "icon": "", "domain": "infra", "summary": "", "answers": []string{}, "depends_on": []string{}, "body": "Текст.\n"}
	if code, v := e.do(c, "POST", "/api/v1/pages/"+id+"/save", js(map[string]any{"base_commit": commit, "gen": gen, "seq": seq, "page": page})); code != 200 {
		t.Fatalf("publish: %d %v", code, v)
	}
	if ev := events.next(t); ev["type"] != "published" || ev["kept"] != true {
		t.Fatalf("published event: %v", ev)
	}
	newCommit, d := source()
	if d == nil || d["base_commit"] != newCommit || newCommit == commit {
		t.Fatalf("the draft must stay on the new commit: %v", d)
	}

	// Publishing everything ends the draft; its old gen is refused after.
	last := d["seq"].(float64)
	page["body"] = "Текст два.\n"
	if code, v := e.do(c, "POST", "/api/v1/pages/"+id+"/save", js(map[string]any{"base_commit": newCommit, "gen": gen, "seq": last, "page": page})); code != 200 {
		t.Fatalf("publish all: %d %v", code, v)
	}
	if ev := events.next(t); ev["type"] != "published" || ev["kept"] != false {
		t.Fatalf("published event: %v", ev)
	}
	if _, d := source(); d != nil {
		t.Fatalf("draft must be gone: %v", d)
	}
	if code, _ := update(gen, newCommit, "late"); code != 409 {
		t.Fatalf("an update to a published draft must be refused: %d", code)
	}

	// Discarding ends the draft for everyone.
	head, _ := source()
	code, v = update("", head, "again")
	if code != 200 || v["gen"] == gen {
		t.Fatalf("a new draft: %d %v", code, v)
	}
	events.next(t)
	if code, _ := e.do(c, "POST", "/api/v1/pages/"+id+"/draft/discard", "{}"); code != 200 {
		t.Fatal("discard failed")
	}
	if ev := events.next(t); ev["type"] != "reset" || ev["reason"] != "discarded" {
		t.Fatalf("discard event: %v", ev)
	}
	if _, d := source(); d != nil {
		t.Fatalf("draft must be gone after discard: %v", d)
	}
}

type eventStream struct {
	ch chan map[string]any
}

// events opens the event stream of a page and returns once it is connected.
func (e *env) events(c *http.Client, id string) *eventStream {
	e.t.Helper()
	resp, err := c.Get(e.srv.URL + "/api/v1/pages/" + id + "/draft/events")
	if err != nil {
		e.t.Fatal(err)
	}
	if resp.StatusCode != 200 {
		e.t.Fatalf("events: %d", resp.StatusCode)
	}
	e.t.Cleanup(func() { resp.Body.Close() })
	s := &eventStream{ch: make(chan map[string]any, 16)}
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				var v map[string]any
				json.Unmarshal([]byte(data), &v)
				s.ch <- v
			}
		}
	}()
	return s
}

func (s *eventStream) next(t *testing.T) map[string]any {
	t.Helper()
	select {
	case v := <-s.ch:
		return v
	case <-time.After(3 * time.Second):
		t.Fatal("no event")
		return nil
	}
}
