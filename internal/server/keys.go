package server

import (
	"crypto/rand"
	"encoding/base64"
	"net/http"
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

// createKey returns the key itself only once; the server keeps its hash.
func (s *Server) createKey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string `json:"name"`
		CanWrite bool   `json:"can_write"`
	}
	if !decode(w, r, &in) {
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len([]rune(name)) > maxKeyName {
		writeError(w, http.StatusBadRequest, "name the key, up to 64 characters")
		return
	}
	u := userOf(r)
	if in.CanWrite && u.Role == store.RoleReader {
		writeError(w, http.StatusForbidden, "readers cannot edit, so their keys only read")
		return
	}
	ks, err := store.ListKeys(r.Context(), s.store.DB(), s.space.ID, u.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	if len(ks) >= maxKeysUser {
		writeError(w, http.StatusBadRequest, "too many keys, revoke one first")
		return
	}
	for _, k := range ks {
		if k.Name == name {
			writeError(w, http.StatusConflict, "you already have a key with this name")
			return
		}
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		s.fail(w, err)
		return
	}
	token := keyPrefix + base64.RawURLEncoding.EncodeToString(b)
	k, err := store.CreateKey(r.Context(), s.store.DB(), s.space.ID, u.ID, name, tokenHash(token), in.CanWrite)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"key": k, "token": token})
}

func (s *Server) deleteKey(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid key id")
		return
	}
	ok, err := store.DeleteKey(r.Context(), s.store.DB(), s.space.ID, userOf(r).ID, id)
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
