package server

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nitka/internal/files"
	"nitka/internal/secret"
)

func TestMoveFilesToExternalStorageAndBack(t *testing.T) {
	e := newEnv(t)
	box, err := secret.Load(filepath.Join(t.TempDir(), "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	e.h.SetBox(box)
	builtin, external := t.TempDir(), t.TempDir()
	e.h.SetFiles(files.Dir(builtin), 1<<20)
	e.h.openExternal = func(url, region, bucket, access, secret string) (files.Blobs, error) {
		if bucket == "bad" {
			return failing{}, nil
		}
		return files.Dir(external), nil
	}
	c := e.client()
	e.do(c, "POST", "/api/v1/auth/register", `{"token":"`+e.h.setupToken+`","login":"`+e.login+`","password":"secret-pass-1"}`)

	var ids []string
	for i := range 3 {
		_, v := e.upload(c, "a.txt", []byte(strings.Repeat("x", i+1)))
		ids = append(ids, v["id"].(string))
	}

	if code, v := e.do(c, "GET", "/api/v1/files/storage", ""); code != 200 || v["active"] != "builtin" || v["external"] != nil {
		t.Fatalf("state %d %v", code, v)
	}
	if code, v := e.do(c, "PUT", "/api/v1/files/storage", `{"url":"https://s3.example.com","bucket":"bad","access_key":"a","secret_key":"s"}`); code != 400 || !strings.Contains(v["error"].(string), "check failed") {
		t.Fatalf("bad storage saved: %d %v", code, v)
	}
	if code, _ := e.do(c, "PUT", "/api/v1/files/storage", `{"url":"https://s3.example.com","bucket":"b","access_key":"a"}`); code != 400 {
		t.Fatalf("saved without a secret: %d", code)
	}
	code, v := e.do(c, "PUT", "/api/v1/files/storage", `{"url":"https://s3.example.com/","region":"eu-central-1","bucket":"b","access_key":"a","secret_key":"very-secret"}`)
	ext, _ := v["external"].(map[string]any)
	if code != 200 || v["active"] != "builtin" || ext["url"] != "https://s3.example.com" || ext["has_secret"] != true {
		t.Fatalf("save %d %v", code, v)
	}
	if code, _ := e.do(c, "POST", "/api/v1/files/storage/check", `{"url":"https://s3.example.com","bucket":"b","access_key":"a"}`); code != 200 {
		t.Fatalf("check with the saved secret: %d", code)
	}
	var raw []byte
	e.space.Store.DB().QueryRow(t.Context(), `SELECT secret_key FROM file_storage WHERE space_id = $1`, e.space.ID).Scan(&raw)
	if bytes.Contains(raw, []byte("very-secret")) {
		t.Fatal("secret key is stored in the clear")
	}

	e.moveTo(c, "external")
	for _, id := range ids {
		key := files.Key(e.space.ID, id)
		for _, dir := range []string{builtin, external} {
			if _, err := os.Stat(filepath.Join(dir, key)); err != nil {
				t.Fatalf("%s in %s: %v", id, dir, err)
			}
		}
	}
	_, v = e.upload(c, "new.txt", []byte("new"))
	newKey := files.Key(e.space.ID, v["id"].(string))
	if _, err := os.Stat(filepath.Join(external, newKey)); err != nil {
		t.Fatal("upload did not go to the external storage")
	}
	if _, err := os.Stat(filepath.Join(builtin, newKey)); err == nil {
		t.Fatal("upload went to the built-in storage")
	}
	if resp, _ := c.Get(e.srv.URL + "/files/" + ids[2]); resp.StatusCode != 200 {
		t.Fatalf("serve after move: %d", resp.StatusCode)
	}
	if code, _ := e.do(c, "POST", "/api/v1/files/storage/forget", `{}`); code != 409 {
		t.Fatalf("forgot the storage in use: %d", code)
	}
	if code, _ := e.do(c, "POST", "/api/v1/files/storage/move", `{"to":"external"}`); code != 400 {
		t.Fatalf("move to the storage in use: %d", code)
	}

	e.moveTo(c, "builtin")
	if _, err := os.Stat(filepath.Join(builtin, newKey)); err != nil {
		t.Fatal("the new file was not moved back")
	}
	if code, v := e.do(c, "POST", "/api/v1/files/storage/forget", `{}`); code != 200 || v["external"] != nil {
		t.Fatalf("forget %d %v", code, v)
	}
}

func (e *env) moveTo(c *http.Client, to string) {
	e.t.Helper()
	if code, v := e.do(c, "POST", "/api/v1/files/storage/move", `{"to":"`+to+`"}`); code != 200 {
		e.t.Fatalf("move to %s: %d %v", to, code, v)
	}
	for range 100 {
		_, v := e.do(c, "GET", "/api/v1/files/storage", "")
		if m, _ := v["moving"].(map[string]any); m != nil && m["error"] != "" {
			e.t.Fatalf("move failed: %v", m)
		}
		if v["active"] == to && v["moving"] == nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	e.t.Fatalf("move to %s did not end", to)
}

type failing struct{}

func (failing) Put(context.Context, string, io.Reader, int64, string) error {
	return errors.New("access denied")
}
func (failing) Get(context.Context, string) (io.ReadSeekCloser, error) { return nil, files.ErrNotFound }
func (failing) Delete(context.Context, string) error                   { return nil }
