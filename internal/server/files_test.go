package server

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

var png = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00")

func (e *env) upload(c *http.Client, name string, data []byte) (int, map[string]any) {
	e.t.Helper()
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/v1/files", bytes.NewReader(data))
	if name != "" {
		req.Header.Set("X-File-Name", url.PathEscape(name))
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := c.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	var v map[string]any
	json.NewDecoder(resp.Body).Decode(&v)
	return resp.StatusCode, v
}

func office(names ...string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, n := range names {
		w, _ := z.Create(n)
		w.Write([]byte("<x/>"))
	}
	z.Close()
	return b.Bytes()
}

func TestAttachments(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	e.do(c, "POST", "/api/v1/auth/register", `{"token":"`+e.h.setupToken+`","login":"`+e.login+`","password":"secret-pass-1"}`)

	for _, bad := range []struct {
		name string
		data []byte
		code int
	}{
		{"", png, 400},
		{"run.exe", png, 415},
		{"archive.zip", office("a.txt"), 415},
		{"fake.png", []byte("<html><script>alert(1)</script>"), 415},
		{"fake.docx", office("a.txt"), 415},
		{"big.png", append(png, make([]byte, 1<<20)...), 413},
	} {
		if code, v := e.upload(c, bad.name, bad.data); code != bad.code {
			t.Fatalf("%s: %d %v", bad.name, code, v)
		}
	}
	if code, v := e.upload(c, "report.docx", office("[Content_Types].xml", "word/document.xml")); code != 200 || v["image"] != false {
		t.Fatalf("docx: %d %v", code, v)
	}

	code, v := e.upload(c, "../Схема сети.png", png)
	if code != 200 || v["name"] != "Схема сети.png" || v["image"] != true {
		t.Fatalf("upload: %d %v", code, v)
	}
	id, link := v["id"].(string), v["url"].(string)
	if _, again := e.upload(c, "copy.png", png); again["id"] != id {
		t.Fatalf("same content is stored twice: %v", again)
	}

	resp, err := c.Get(e.srv.URL + link)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	h := resp.Header
	if resp.StatusCode != 200 || !bytes.Equal(body, png) || h.Get("Content-Type") != "image/png" ||
		!strings.HasPrefix(h.Get("Content-Disposition"), "inline") || !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("serve: %d %v", resp.StatusCode, h)
	}
	if resp, _ := e.client().Get(e.srv.URL + link); resp.StatusCode != 401 {
		t.Fatalf("file without session: %d", resp.StatusCode)
	}

	_, v = e.do(c, "POST", "/api/v1/pages", `{"title":"Сеть","domain":"infra"}`)
	pageID := v["id"].(string)
	_, s := e.do(c, "GET", "/api/v1/pages/"+pageID+"/source", "")
	p := s["page"].(map[string]any)
	p["body"] = "Офис:\n\n![Схема](" + link + "#w=50)\n\nСм. [схему](" + link + ").\n"
	if code, v := e.do(c, "POST", "/api/v1/pages/"+pageID+"/save", js(map[string]any{"base_commit": s["commit"], "page": p})); code != 200 {
		t.Fatalf("save: %d %v", code, v)
	}
	_, v = e.do(c, "GET", "/api/v1/files?ids="+id, "")
	fs := v["files"].([]any)
	if len(fs) != 1 || len(fs[0].(map[string]any)["pages"].([]any)) != 1 {
		t.Fatalf("file is not linked to the page: %v", v)
	}

	if code, _ := e.do(c, "POST", "/api/v1/files/"+id+"/rename", `{"name":"схема.pdf"}`); code != 400 {
		t.Fatalf("rename changes the type: %d", code)
	}
	if code, v := e.do(c, "POST", "/api/v1/files/"+id+"/rename", `{"name":"Сеть офиса.png"}`); code != 200 || v["name"] != "Сеть офиса.png" {
		t.Fatalf("rename: %d %v", code, v)
	}

	// A linked file stays; an unused one goes after the waiting time.
	_, v = e.upload(c, "notes.txt", []byte("draft notes"))
	unused := v["id"].(string)
	db := e.space.Store.DB()
	if _, err := db.Exec(context.Background(), `UPDATE files SET unused_since = now() - interval '31 days' WHERE space_id = $1`, e.space.ID); err != nil {
		t.Fatal(err)
	}
	list := func() string {
		_, v := e.do(c, "GET", "/api/v1/files", "")
		var ids []string
		for _, f := range v["files"].([]any) {
			ids = append(ids, f.(map[string]any)["id"].(string))
		}
		return strings.Join(ids, ",")
	}
	// Automatic deletion is off by default: nothing goes on its own.
	if err := e.h.CollectFiles(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(list(), unused) {
		t.Fatal("unused file deleted while automatic deletion is off")
	}
	if code, _ := e.do(c, "PUT", "/api/v1/files/settings", `{"ttl_days":0}`); code != 400 {
		t.Fatalf("zero days accepted: %d", code)
	}
	if code, _ := e.do(c, "PUT", "/api/v1/files/settings", `{"ttl_days":30}`); code != 200 {
		t.Fatalf("settings: %d", code)
	}
	if err := e.h.CollectFiles(context.Background()); err != nil {
		t.Fatal(err)
	}
	if left := list(); strings.Contains(left, unused) || !strings.Contains(left, id) {
		t.Fatalf("after collecting: %v", left)
	}

	// One click removes every orphan and keeps the linked file.
	_, v = e.upload(c, "orphan.txt", []byte("nobody links me"))
	orphan := v["id"].(string)
	if code, v := e.do(c, "POST", "/api/v1/files/delete-orphans", "{}"); code != 200 || v["deleted"] != float64(1) {
		t.Fatalf("delete orphans: %d %v", code, v)
	}
	if left := list(); strings.Contains(left, orphan) || !strings.Contains(left, id) {
		t.Fatalf("after deleting orphans: %v", left)
	}

	if code, _ := e.do(c, "POST", "/api/v1/files/"+id+"/delete", "{}"); code != 200 {
		t.Fatalf("delete: %d", code)
	}
	if resp, _ := c.Get(e.srv.URL + link); resp.StatusCode != 404 {
		t.Fatalf("deleted file is served: %d", resp.StatusCode)
	}
	_, s = e.do(c, "GET", "/api/v1/pages/"+pageID+"/source", "")
	if b := s["page"].(map[string]any)["body"].(string); strings.Contains(b, "/files/") || !strings.Contains(b, "Офис:") {
		t.Fatalf("deleted file stays on the page: %q", b)
	}
}
