package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"nitka/internal/files"
	"nitka/internal/store"
)

const checkTimeout = 30 * time.Second

// moves is the state of copying files to another storage in this process.
type moves struct {
	mu      sync.Mutex
	running bool
	ctx     context.Context
}

func (s *Server) routesStorage() {
	s.mux.HandleFunc("GET /api/v1/files/storage", s.admin(s.storageState))
	s.mux.HandleFunc("PUT /api/v1/files/storage", s.admin(s.setStorage))
	s.mux.HandleFunc("POST /api/v1/files/storage/check", s.admin(s.checkStorage))
	s.mux.HandleFunc("POST /api/v1/files/storage/move", s.admin(s.moveStorage))
	s.mux.HandleFunc("POST /api/v1/files/storage/forget", s.admin(s.forgetStorage))
}

// StartFiles puts the storage chosen by the admin in use and goes on with a
// move that a restart broke off. Moves run until ctx is done.
func (s *Server) StartFiles(ctx context.Context) error {
	s.moves.ctx = ctx
	st, err := store.GetStorage(ctx, s.store.DB(), s.space.ID)
	if err != nil {
		return err
	}
	if st.Active == store.StorageExternal {
		// The server starts anyway, so the admin can fix the settings in the web.
		if b, err := s.storageOf(st, store.StorageExternal); err != nil {
			s.log.Error("external file storage", "err", err)
		} else {
			s.blobs.Set(b)
		}
	}
	if st.MovingTo != nil && st.MoveError == "" {
		go s.runMove()
	}
	return nil
}

func (s *Server) storageOf(st *store.Storage, kind string) (files.Blobs, error) {
	if kind == store.StorageBuiltin {
		return s.builtin, nil
	}
	if st.URL == "" {
		return nil, errors.New("the external storage is not set up")
	}
	secret := ""
	if st.Secret != nil {
		plain, err := s.box.Open(st.Secret)
		if err != nil {
			return nil, errors.New("the saved secret key cannot be read, the key file of the wiki has changed: enter it again")
		}
		secret = string(plain)
	}
	return s.openExternal(st.URL, st.Region, st.Bucket, st.AccessKey, secret)
}

func openS3(url, region, bucket, access, secret string) (files.Blobs, error) {
	return files.NewS3(url, access, secret, bucket, region)
}

type storageJSON struct {
	Active   string        `json:"active"`
	External *externalJSON `json:"external"`
	Moving   *moveJSON     `json:"moving"`
	MovedAt  *time.Time    `json:"moved_at"`
}

type externalJSON struct {
	URL       string `json:"url"`
	Region    string `json:"region"`
	Bucket    string `json:"bucket"`
	AccessKey string `json:"access_key"`
	HasSecret bool   `json:"has_secret"`
}

type moveJSON struct {
	To    string `json:"to"`
	Moved int    `json:"moved"`
	Total int    `json:"total"`
	Error string `json:"error"`
}

func (s *Server) noStorage(w http.ResponseWriter) bool {
	if s.blobs == nil || s.box == nil {
		writeError(w, http.StatusServiceUnavailable, "file storage is not set up on this server")
		return true
	}
	return false
}

func (s *Server) sendStorage(w http.ResponseWriter, r *http.Request) {
	st, err := store.GetStorage(r.Context(), s.store.DB(), s.space.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	res := storageJSON{Active: st.Active, MovedAt: st.MovedAt}
	if st.URL != "" {
		res.External = &externalJSON{URL: st.URL, Region: st.Region, Bucket: st.Bucket, AccessKey: st.AccessKey, HasSecret: st.Secret != nil}
	}
	if st.MovingTo != nil {
		res.Moving = &moveJSON{To: *st.MovingTo, Moved: st.Moved, Total: st.ToMove, Error: st.MoveError}
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) storageState(w http.ResponseWriter, r *http.Request) {
	if s.noStorage(w) {
		return
	}
	s.sendStorage(w, r)
}

type externalIn struct {
	URL       string `json:"url"`
	Region    string `json:"region"`
	Bucket    string `json:"bucket"`
	AccessKey string `json:"access_key"`
	SecretKey string `json:"secret_key"`
}

// tryExternal opens and checks the external storage described by in; an
// empty secret key means the saved one. It answers the error itself.
func (s *Server) tryExternal(w http.ResponseWriter, r *http.Request, in *externalIn) (*store.Storage, bool) {
	st, err := store.GetStorage(r.Context(), s.store.DB(), s.space.ID)
	if err != nil {
		s.fail(w, err)
		return nil, false
	}
	in.URL = strings.TrimRight(strings.TrimSpace(in.URL), "/")
	in.Region, in.Bucket = strings.TrimSpace(in.Region), strings.TrimSpace(in.Bucket)
	in.AccessKey, in.SecretKey = strings.TrimSpace(in.AccessKey), strings.TrimSpace(in.SecretKey)
	try := *st
	try.URL, try.Region, try.Bucket, try.AccessKey = in.URL, in.Region, in.Bucket, in.AccessKey
	if in.SecretKey != "" {
		try.Secret = s.box.Seal([]byte(in.SecretKey))
	}
	if try.AccessKey == "" || try.Secret == nil {
		writeError(w, http.StatusBadRequest, "enter the access key and the secret key")
		return nil, false
	}
	b, err := s.storageOf(&try, store.StorageExternal)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return nil, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), checkTimeout)
	defer cancel()
	if err := files.Check(ctx, b); err != nil {
		if ctx.Err() != nil {
			err = errors.New("the storage did not answer in time")
		}
		writeError(w, http.StatusBadRequest, "the check failed: "+err.Error())
		return nil, false
	}
	return &try, true
}

func (s *Server) checkStorage(w http.ResponseWriter, r *http.Request) {
	if s.noStorage(w) {
		return
	}
	var in externalIn
	if !decode(w, r, &in) {
		return
	}
	if _, ok := s.tryExternal(w, r, &in); ok {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}
}

// setStorage saves the external storage after checking it. While it is in
// use the files are not copied: it must be the same bucket, with new keys.
func (s *Server) setStorage(w http.ResponseWriter, r *http.Request) {
	if s.noStorage(w) {
		return
	}
	var in externalIn
	if !decode(w, r, &in) {
		return
	}
	if s.moveRunning() {
		writeError(w, http.StatusConflict, "files are being moved; wait until it ends")
		return
	}
	st, ok := s.tryExternal(w, r, &in)
	if !ok {
		return
	}
	var secret []byte
	if in.SecretKey != "" {
		secret = st.Secret
	}
	if err := store.SetExternalStorage(r.Context(), s.store.DB(), s.space.ID, st.URL, st.Region, st.Bucket, st.AccessKey, secret); err != nil {
		s.fail(w, err)
		return
	}
	if st.Active == store.StorageExternal {
		b, err := s.storageOf(st, store.StorageExternal)
		if err != nil {
			s.fail(w, err)
			return
		}
		s.blobs.Set(b)
	}
	s.note(r, "", "storage.set", st.URL+"/"+st.Bucket, "")
	s.sendStorage(w, r)
}

func (s *Server) forgetStorage(w http.ResponseWriter, r *http.Request) {
	if s.noStorage(w) {
		return
	}
	ok, err := store.ForgetExternalStorage(r.Context(), s.store.DB(), s.space.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusConflict, "the external storage is in use or files are being moved")
		return
	}
	s.note(r, "", "storage.forget", "", "")
	s.sendStorage(w, r)
}

// moveStorage starts copying every file to the other storage, or retries a
// move that failed. The wiki switches when all are copied.
func (s *Server) moveStorage(w http.ResponseWriter, r *http.Request) {
	if s.noStorage(w) {
		return
	}
	var in struct {
		To string `json:"to"`
	}
	if !decode(w, r, &in) {
		return
	}
	ctx, db := r.Context(), s.store.DB()
	st, err := store.GetStorage(ctx, db, s.space.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	switch {
	case in.To != store.StorageBuiltin && in.To != store.StorageExternal:
		writeError(w, http.StatusBadRequest, "move to builtin or external")
		return
	case in.To == st.Active:
		writeError(w, http.StatusBadRequest, "the files are already there")
		return
	case in.To == store.StorageExternal && st.URL == "":
		writeError(w, http.StatusBadRequest, "set up the external storage first")
		return
	case s.moveRunning():
		writeError(w, http.StatusConflict, "files are already being moved")
		return
	}
	all, err := store.FileBlobs(ctx, db, s.space.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	ok, err := store.StartMove(ctx, db, s.space.ID, in.To, len(all))
	if err != nil {
		s.fail(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusConflict, "files are being moved the other way")
		return
	}
	go s.runMove()
	s.note(r, "", "storage.move", "", in.To)
	s.sendStorage(w, r)
}

func (s *Server) moveRunning() bool {
	s.moves.mu.Lock()
	defer s.moves.mu.Unlock()
	return s.moves.running
}

func (s *Server) runMove() {
	s.moves.mu.Lock()
	if s.moves.running {
		s.moves.mu.Unlock()
		return
	}
	s.moves.running = true
	ctx := s.moves.ctx
	s.moves.mu.Unlock()
	defer func() {
		s.moves.mu.Lock()
		s.moves.running = false
		s.moves.mu.Unlock()
	}()
	if ctx == nil {
		ctx = context.Background()
	}
	err := s.move(ctx)
	if err == nil || ctx.Err() != nil {
		return
	}
	s.log.Error("move files", "err", err)
	if err := store.MoveFailed(ctx, s.store.DB(), s.space.ID, err.Error()); err != nil {
		s.log.Error("move files", "err", err)
	}
}

// move copies in passes until a pass finds nothing new, then holds uploads
// for a moment to copy what came in meanwhile and switches.
func (s *Server) move(ctx context.Context) error {
	db := s.store.DB()
	st, err := store.GetStorage(ctx, db, s.space.ID)
	if err != nil || st.MovingTo == nil {
		return err
	}
	target, err := s.storageOf(st, *st.MovingTo)
	if err != nil {
		return err
	}
	from := s.blobs.Active()
	s.blobs.BeginMove(target)
	copied := map[string]bool{}
	copyOne := func(o files.Object) error {
		if copied[o.Key] {
			return nil
		}
		if err := files.Copy(ctx, from, target, o); err != nil {
			return fmt.Errorf("could not copy a file: %w", err)
		}
		copied[o.Key] = true
		return nil
	}
	for {
		all, err := store.FileBlobs(ctx, db, s.space.ID)
		if err != nil {
			s.blobs.EndMove()
			return err
		}
		n := len(copied)
		for i, f := range all {
			if err := copyOne(files.Object{Key: files.Key(s.space.ID, f.ID), Mime: f.Mime, Size: f.Size}); err != nil {
				s.blobs.EndMove()
				return err
			}
			if i%20 == 19 {
				store.MoveProgress(ctx, db, s.space.ID, len(copied), len(all))
			}
		}
		store.MoveProgress(ctx, db, s.space.ID, len(copied), len(all))
		if len(copied) == n {
			break
		}
	}
	err = s.blobs.FinishMove(func(written []files.Object) error {
		for _, o := range written {
			if err := copyOne(o); err != nil {
				return err
			}
		}
		return store.MoveDone(ctx, db, s.space.ID)
	})
	if err != nil {
		s.blobs.EndMove()
	}
	return err
}
