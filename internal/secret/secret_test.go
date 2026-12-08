package secret

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadMakesKeyOnceAndSeals(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "secret.key")
	a, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("key file %v %v", st, err)
	}
	sealed := a.Seal([]byte("token"))
	if bytes.Contains(sealed, []byte("token")) {
		t.Fatal("sealed value shows the secret")
	}
	b, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if plain, err := b.Open(sealed); err != nil || string(plain) != "token" {
		t.Fatalf("open with the same key: %q %v", plain, err)
	}
	other, err := Load(filepath.Join(t.TempDir(), "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Open(sealed); !errors.Is(err, ErrBadKey) {
		t.Fatalf("open with another key: %v", err)
	}
}

func TestLoadRejectsBrokenFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secret.key")
	os.WriteFile(path, []byte("short"), 0o600)
	if _, err := Load(path); err == nil {
		t.Fatal("broken key file accepted")
	}
}
