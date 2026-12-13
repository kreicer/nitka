package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"nitka/internal/files"
	"nitka/internal/store"
)

const uploadPath = "/api/v1/files"

// SetFiles turns attachments on with the built-in storage of the server.
// Without it uploads answer 503.
func (s *Server) SetFiles(builtin files.Blobs, maxBytes int64) {
	s.builtin, s.blobs, s.maxUpload = builtin, files.NewLive(builtin), maxBytes
}

func (s *Server) routesFiles() {
	s.mux.HandleFunc("POST "+uploadPath, s.editor(s.uploadFile))
	s.mux.HandleFunc("GET "+uploadPath, s.member(s.listFiles))
	s.mux.HandleFunc("POST /api/v1/files/{id}/rename", s.editor(s.renameFile))
	s.mux.HandleFunc("POST /api/v1/files/{id}/delete", s.admin(s.deleteFile))
	s.mux.HandleFunc("POST /api/v1/files/delete-orphans", s.admin(s.deleteOrphans))
	s.mux.HandleFunc("PUT /api/v1/files/settings", s.admin(s.setFileSettings))
	s.mux.HandleFunc("GET /files/{id}", s.reader(s.serveFile))
}

type fileJSON struct {
	*store.File
	URL   string `json:"url"`
	Image bool   `json:"image"`
}

func toJSON(f *store.File) fileJSON {
	t, _ := files.TypeOf(f.Name)
	return fileJSON{File: f, URL: "/files/" + f.ID, Image: t.Image && t.Mime == f.Mime}
}

// uploadFile takes the raw file as the body and its name in X-File-Name
// (URL-encoded). A cross-site form cannot set that header, which keeps this
// non-JSON request safe from CSRF.
func (s *Server) uploadFile(w http.ResponseWriter, r *http.Request) {
	raw, err := url.PathUnescape(r.Header.Get("X-File-Name"))
	if err != nil {
		raw = ""
	}
	f, err := s.addFile(r.Context(), userOf(r), raw, r.Body)
	var re *rejected
	if errors.As(err, &re) {
		writeError(w, re.status, re.msg)
		return
	}
	s.sendFile(w, f, err)
}

// rejected is an upload refused for a reason the user can fix.
type rejected struct {
	status int
	msg    string
}

func (e *rejected) Error() string { return e.msg }

// addFile stores an uploaded file, or returns the same one stored before.
func (s *Server) addFile(ctx context.Context, u *store.User, rawName string, body io.Reader) (*store.File, error) {
	if s.blobs == nil {
		return nil, &rejected{http.StatusServiceUnavailable, "attachments are not set up on this server"}
	}
	name := files.CleanName(rawName)
	if name == "" {
		return nil, &rejected{http.StatusBadRequest, "file name is missing"}
	}
	t, err := files.TypeOf(name)
	if err != nil {
		return nil, &rejected{http.StatusUnsupportedMediaType, "this type of file is not allowed; allowed: " + files.Allowed}
	}
	tmp, err := os.CreateTemp("", "nitka-upload-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	sum := sha256.New()
	size, err := io.Copy(io.MultiWriter(tmp, sum), body)
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		return nil, &rejected{http.StatusRequestEntityTooLarge, fmt.Sprintf("the file is larger than %d MB", s.maxUpload>>20)}
	case err != nil:
		return nil, &rejected{http.StatusBadRequest, "upload was interrupted"}
	case size == 0:
		return nil, &rejected{http.StatusBadRequest, "the file is empty"}
	}
	if err := t.Check(tmp, size); err != nil {
		return nil, &rejected{http.StatusUnsupportedMediaType, err.Error()}
	}
	f := &store.File{ID: files.NewID(), Name: name, Mime: t.Mime, Size: size, SHA256: hex.EncodeToString(sum.Sum(nil))}
	if old, err := store.FileBySHA(ctx, s.store.DB(), s.space.ID, f.SHA256); err != nil || old != nil {
		return old, err
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	key := files.Key(s.space.ID, f.ID)
	if err := s.blobs.Put(ctx, key, tmp, size, t.Mime); err != nil {
		return nil, err
	}
	err = store.AddFile(ctx, s.store.DB(), s.space.ID, f, u.ID)
	if errors.Is(err, store.ErrFileExists) {
		// The same file came in a parallel request.
		s.blobs.Delete(ctx, key)
		return store.FileBySHA(ctx, s.store.DB(), s.space.ID, f.SHA256)
	}
	if err != nil {
		return nil, err
	}
	return store.FileByID(ctx, s.store.DB(), s.space.ID, f.ID)
}

func (s *Server) sendFile(w http.ResponseWriter, f *store.File, err error) {
	switch {
	case err != nil:
		s.fail(w, err)
	case f == nil:
		writeError(w, http.StatusNotFound, "file not found")
	default:
		writeJSON(w, http.StatusOK, toJSON(f))
	}
}

// listFiles returns the files given in ids (comma-separated), or all.
func (s *Server) listFiles(w http.ResponseWriter, r *http.Request) {
	var ids []string
	if q := r.URL.Query(); !q.Has("ids") {
		if err := store.MarkUnusedFiles(r.Context(), s.store.DB(), s.space.ID); err != nil {
			s.fail(w, err)
			return
		}
	} else {
		ids = []string{}
		for id := range strings.SplitSeq(q.Get("ids"), ",") {
			if id = strings.TrimSpace(id); id != "" {
				ids = append(ids, id)
			}
		}
	}
	fs, err := store.ListFiles(r.Context(), s.store.DB(), s.space.ID, ids)
	if err != nil {
		s.fail(w, err)
		return
	}
	res := make([]fileJSON, len(fs))
	var total int64
	for i, f := range fs {
		res[i] = toJSON(f)
		total += f.Size
	}
	days, err := store.FileTTLDays(r.Context(), s.store.DB(), s.space.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": res, "total": total, "ttl_days": days})
}

// setFileSettings turns automatic deletion of unused files on for ttl_days,
// or off for null.
func (s *Server) setFileSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		TTLDays *int `json:"ttl_days"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.TTLDays != nil && (*in.TTLDays < 1 || *in.TTLDays > 3650) {
		writeError(w, http.StatusBadRequest, "keep files from 1 to 3650 days")
		return
	}
	if err := store.SetFileTTLDays(r.Context(), s.store.DB(), s.space.ID, in.TTLDays); err != nil {
		s.fail(w, err)
		return
	}
	detail := "off"
	if in.TTLDays != nil {
		detail = strconv.Itoa(*in.TTLDays)
	}
	s.note(r, "", "settings.files", "", detail)
	writeJSON(w, http.StatusOK, map[string]any{"ttl_days": in.TTLDays})
}

// deleteOrphans removes every file no page, draft or conflict uses. A file
// that gets linked while this runs is kept: the check is repeated per file.
func (s *Server) deleteOrphans(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ids, err := store.OrphanFiles(ctx, s.store.DB(), s.space.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	deleted := 0
	for _, id := range ids {
		ok, err := store.DeleteOrphan(ctx, s.store.DB(), s.space.ID, id)
		if err != nil {
			s.fail(w, err)
			return
		}
		if !ok {
			continue
		}
		if s.blobs != nil {
			if err := s.blobs.Delete(ctx, files.Key(s.space.ID, id)); err != nil {
				s.fail(w, err)
				return
			}
		}
		deleted++
	}
	if deleted > 0 {
		s.note(r, "", "files.delete_unused", "", strconv.Itoa(deleted))
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": deleted})
}

func (s *Server) renameFile(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &in) {
		return
	}
	ctx, id := r.Context(), r.PathValue("id")
	f, err := store.FileByID(ctx, s.store.DB(), s.space.ID, id)
	if err != nil || f == nil {
		s.sendFile(w, f, err)
		return
	}
	name := files.CleanName(in.Name)
	if t, err := files.TypeOf(name); err != nil || t.Mime != f.Mime {
		writeError(w, http.StatusBadRequest, "keep the extension of the file")
		return
	}
	if err := store.RenameFile(ctx, s.store.DB(), s.space.ID, id, name); err != nil {
		s.fail(w, err)
		return
	}
	f, err = store.FileByID(ctx, s.store.DB(), s.space.ID, id)
	s.sendFile(w, f, err)
}

// deleteFile removes a file at once and takes it out of the pages: for files
// that must not be kept, such as personal data uploaded by mistake.
func (s *Server) deleteFile(w http.ResponseWriter, r *http.Request) {
	ctx, id := r.Context(), r.PathValue("id")
	f, err := store.FileByID(ctx, s.store.DB(), s.space.ID, id)
	if err != nil || f == nil {
		s.sendFile(w, f, err)
		return
	}
	if err := s.space.UnlinkFile(ctx, userOf(r).Login, id, f.Name); err != nil {
		s.fail(w, err)
		return
	}
	if err := s.removeFile(ctx, id); err != nil {
		s.fail(w, err)
		return
	}
	s.note(r, "", "file.delete", f.Name, "")
	writeJSON(w, http.StatusOK, map[string]any{})
}

func (s *Server) removeFile(ctx context.Context, id string) error {
	if s.blobs != nil {
		if err := s.blobs.Delete(ctx, files.Key(s.space.ID, id)); err != nil {
			return err
		}
	}
	return store.DeleteFile(ctx, s.store.DB(), s.space.ID, id)
}

// CollectFiles deletes files unused for longer than the space allows. Off by
// default: then it does nothing.
func (s *Server) CollectFiles(ctx context.Context) error {
	if s.blobs == nil {
		return nil
	}
	ids, err := store.ExpiredFiles(ctx, s.store.DB(), s.space.ID)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.removeFile(ctx, id); err != nil {
			return err
		}
		s.log.Info("deleted unused file", "id", id)
	}
	return nil
}

// serveFile gives guests only the files of published pages.
func (s *Server) serveFile(w http.ResponseWriter, r *http.Request) {
	ctx, id := r.Context(), r.PathValue("id")
	if guest(r) {
		on, err := store.FileOnPage(ctx, s.store.DB(), s.space.ID, id)
		if err != nil {
			s.fail(w, err)
			return
		}
		if !on {
			http.Error(w, "file not found", http.StatusNotFound)
			return
		}
	}
	f, err := store.FileByID(ctx, s.store.DB(), s.space.ID, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	if f == nil || s.blobs == nil {
		http.Error(w, "file not found", http.StatusNotFound)
		return
	}
	obj, err := s.blobs.Get(ctx, files.Key(s.space.ID, f.ID))
	if errors.Is(err, files.ErrNotFound) {
		http.Error(w, "file not found", http.StatusNotFound)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	defer obj.Close()
	h := w.Header()
	disposition := "attachment"
	if files.Inline(f.Mime) {
		disposition = "inline"
	}
	h.Set("Content-Type", f.Mime)
	h.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": f.Name}))
	h.Set("ETag", `"`+f.SHA256+`"`)
	h.Set("Cache-Control", "private, max-age=31536000, immutable")
	// Nothing in a file may run as the wiki.
	h.Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; style-src 'unsafe-inline'; sandbox")
	http.ServeContent(w, r, "", f.Created, obj)
}
