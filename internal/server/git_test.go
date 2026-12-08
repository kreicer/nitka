package server

import (
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"nitka/internal/mirror"
	"nitka/internal/secret"
)

func TestGitSettings(t *testing.T) {
	e := newEnv(t)
	box, err := secret.Load(filepath.Join(t.TempDir(), "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	e.h.SetMirror(&mirror.Syncer{
		Space: e.space.ID, Repo: e.space.Repo, Store: e.space.Store, Box: box,
		Git: &mirror.Git{}, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	e.h.SetBox(box)
	admin := e.client()
	e.do(admin, "POST", "/api/v1/auth/register", `{"token":"`+e.h.setupToken+`","login":"`+e.login+`","password":"secret-pass-1"}`)

	code, v := e.do(admin, "GET", "/api/v1/git", "")
	key, _ := v["public_key"].(string)
	if code != 200 || v["url"] != "" || !strings.HasPrefix(key, "ssh-ed25519 ") {
		t.Fatalf("first state %d %v", code, v)
	}
	if _, v = e.do(admin, "GET", "/api/v1/git", ""); v["public_key"] != key {
		t.Fatal("the key changed without asking")
	}

	for body, want := range map[string]string{
		`{"url":"/srv/wiki.git"}`:                                         "https",
		`{"url":"https://github.com/acme/wiki.git","token":"t"}`:          "login",
		`{"url":"https://github.com/acme/wiki.git","username":"me"}`:      "token",
		`{"url":"https://me:t@github.com/acme/wiki.git","username":"me"}`: "fields",
	} {
		if code, v := e.do(admin, "PUT", "/api/v1/git", body); code != 400 || !strings.Contains(v["error"].(string), want) {
			t.Errorf("%s: %d %v", body, code, v)
		}
	}

	code, v = e.do(admin, "PUT", "/api/v1/git", `{"url":"https://github.com/acme/wiki.git","username":"me","token":"s3cret-token"}`)
	if code != 200 || v["auth"] != "https" || v["has_token"] != true || v["username"] != "me" {
		t.Fatalf("save https %d %v", code, v)
	}
	code, v = e.do(admin, "PUT", "/api/v1/git", `{"url":"https://github.com/acme/other.git","username":"me"}`)
	if code != 200 || v["has_token"] != true {
		t.Fatalf("token was not kept: %d %v", code, v)
	}
	var raw []byte
	e.space.Store.DB().QueryRow(t.Context(), `SELECT token FROM git_remotes WHERE space_id = $1`, e.space.ID).Scan(&raw)
	if strings.Contains(string(raw), "s3cret") {
		t.Fatal("token is stored in the clear")
	}

	code, v = e.do(admin, "PUT", "/api/v1/git", `{"url":"git@github.com:acme/wiki.git","username":"me"}`)
	if code != 200 || v["auth"] != "ssh" || v["username"] != "" || v["public_key"] != key {
		t.Fatalf("save ssh %d %v", code, v)
	}
	if _, v = e.do(admin, "POST", "/api/v1/git/key", `{}`); v["public_key"] == key {
		t.Fatal("new key is the old one")
	}
	if code, v = e.do(admin, "POST", "/api/v1/git/off", `{}`); code != 200 || v["url"] != "" || v["has_token"] != false {
		t.Fatalf("turn off %d %v", code, v)
	}

	if code, _ := e.do(e.client(), "GET", "/api/v1/git", ""); code != 401 {
		t.Fatalf("without session: %d", code)
	}
}
