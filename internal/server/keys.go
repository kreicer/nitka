package server

import (
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"nitka/internal/store"
)

const (
	keyPrefix   = "nitka_"
	maxKeyName  = 64
	maxKeysUser = 20
)

func (s *Server) routesKeys() {
	s.mux.HandleFunc("GET /api/v1/keys", s.member(s.listKeys))
	s.mux.HandleFunc("POST /api/v1/keys", s.member(s.createKey))
	s.mux.HandleFunc("POST /api/v1/keys/{id}/rename", s.member(s.renameKey))
	s.mux.HandleFunc("POST /api/v1/keys/{id}/rotate", s.member(s.rotateKey))
	s.mux.HandleFunc("POST /api/v1/keys/{id}/delete", s.member(s.deleteKey))
}

func (s *Server) listKeys(w http.ResponseWriter, r *http.Request) {
	ks, err := store.ListKeys(r.Context(), s.store.DB(), s.space.ID, userOf(r).ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"keys": ks})
}

// keyNames lists the names of the keys of the user making the request.
func (s *Server) keyNames(r *http.Request) ([]string, error) {
	ks, err := store.ListKeys(r.Context(), s.store.DB(), s.space.ID, userOf(r).ID)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(ks))
	for i, k := range ks {
		names[i] = k.Name
	}
	return names, nil
}

// newKeyToken makes a key and the hash the server keeps of it.
func newKeyToken() (token, hash string) {
	b := make([]byte, 32)
	rand.Read(b)
	token = keyPrefix + base64.RawURLEncoding.EncodeToString(b)
	return token, tokenHash(token)
}

// keyName makes a name like key-7k2q that none of names has.
func keyName(names []string) string {
	for {
		name := "key-" + strings.ToLower(rand.Text()[:4])
		if !slices.Contains(names, name) {
			return name
		}
	}
}

// createKey returns the key itself only once; the server keeps its hash.
// Without a name the key gets one like key-7k2q.
func (s *Server) createKey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string `json:"name"`
		CanWrite bool   `json:"can_write"`
	}
	if !decode(w, r, &in) {
		return
	}
	u := userOf(r)
	if in.CanWrite && u.Role == store.RoleReader {
		writeError(w, http.StatusForbidden, "readers cannot edit, so their keys only read")
		return
	}
	names, err := s.keyNames(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	if len(names) >= maxKeysUser {
		writeError(w, http.StatusBadRequest, "too many keys, revoke one first")
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = keyName(names)
	} else if !s.checkKeyName(w, name, names) {
		return
	}
	token, hash := newKeyToken()
	k, err := store.CreateKey(r.Context(), s.store.DB(), s.space.ID, u.ID, name, hash, in.CanWrite)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.note(r, "", "key.create", name, access(in.CanWrite))
	writeJSON(w, http.StatusOK, map[string]any{"key": k, "token": token})
}

func access(canWrite bool) string {
	if canWrite {
		return "write"
	}
	return "read"
}

func (s *Server) checkKeyName(w http.ResponseWriter, name string, names []string) bool {
	if len([]rune(name)) > maxKeyName {
		writeError(w, http.StatusBadRequest, "name the key, up to 64 characters")
		return false
	}
	if slices.Contains(names, name) {
		writeError(w, http.StatusConflict, "you already have a key with this name")
		return false
	}
	return true
}

func keyID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid key id")
		return 0, false
	}
	return id, true
}

func (s *Server) renameKey(w http.ResponseWriter, r *http.Request) {
	id, ok := keyID(w, r)
	if !ok {
		return
	}
	var in struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &in) {
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "name the key, up to 64 characters")
		return
	}
	names, err := s.keyNames(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !s.checkKeyName(w, name, names) {
		return
	}
	ok, err = store.RenameKey(r.Context(), s.store.DB(), s.space.ID, userOf(r).ID, id, name)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "key not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

// rotateKey keeps the name and access of a key and gives it a new token,
// shown only once; the old token stops working at once.
func (s *Server) rotateKey(w http.ResponseWriter, r *http.Request) {
	id, ok := keyID(w, r)
	if !ok {
		return
	}
	token, hash := newKeyToken()
	k, err := store.RotateKey(r.Context(), s.store.DB(), s.space.ID, userOf(r).ID, id, hash)
	if err != nil {
		s.fail(w, err)
		return
	}
	if k == nil {
		writeError(w, http.StatusNotFound, "key not found")
		return
	}
	s.note(r, "", "key.rotate", k.Name, access(k.CanWrite))
	writeJSON(w, http.StatusOK, map[string]any{"key": k, "token": token})
}

func (s *Server) deleteKey(w http.ResponseWriter, r *http.Request) {
	id, ok := keyID(w, r)
	if !ok {
		return
	}
	name, err := store.DeleteKey(r.Context(), s.store.DB(), s.space.ID, userOf(r).ID, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	if name == "" {
		writeError(w, http.StatusNotFound, "key not found")
		return
	}
	s.note(r, "", "key.revoke", name, "")
	writeJSON(w, http.StatusOK, map[string]any{})
}
