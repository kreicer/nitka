package server

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"nitka/internal/backup"
	"nitka/internal/files"
)

func TestBackupSettingsAndRun(t *testing.T) {
	e := newEnv(t)
	b := &backup.Backup{
		Store: e.space.Store, Repo: e.space.Repo, Files: files.Dir(t.TempDir()), Dir: t.TempDir(),
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	e.h.SetBackups(t.Context(), b)
	c := e.client()
	e.do(c, "POST", "/api/v1/auth/register", `{"token":"`+e.h.setupToken+`","login":"`+e.login+`","password":"secret-pass-1"}`)

	// Backups are server-wide: other tests share the row, so only shapes are checked.
	if code, v := e.do(c, "GET", "/api/v1/backups", ""); code != 200 || v["archives"] == nil || v["dir"] == "" {
		t.Fatalf("state %d %v", code, v)
	}
	for _, body := range []string{
		`{"schedule":"hourly","hour":3,"keep":7}`,
		`{"schedule":"daily","hour":24,"keep":7}`,
		`{"schedule":"daily","hour":3,"keep":0}`,
	} {
		if code, _ := e.do(c, "PUT", "/api/v1/backups", body); code != 400 {
			t.Errorf("%s: %d", body, code)
		}
	}
	code, v := e.do(c, "PUT", "/api/v1/backups", `{"schedule":"weekly","hour":4,"keep":3}`)
	if code != 200 || v["schedule"] != "weekly" || v["hour"] != 4.0 || v["keep"] != 3.0 || v["next_at"] == nil {
		t.Fatalf("save %d %v", code, v)
	}

	if code, v := e.do(c, "POST", "/api/v1/backups/run", `{}`); code != 200 || v["running"] != true {
		t.Fatalf("run %d %v", code, v)
	}
	for range 200 {
		if !b.Running() {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, v := e.do(c, "GET", "/api/v1/backups", ""); len(v["archives"].([]any)) != 1 || v["last_error"] != "" {
		t.Fatalf("after run %v", v)
	}
	e.do(c, "PUT", "/api/v1/backups", `{"schedule":"daily","hour":3,"keep":7}`)
}
