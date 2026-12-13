package server

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"time"

	"nitka/internal/backup"
	"nitka/internal/store"
)

// SetBackups turns the backup settings on; backups made from the web run
// until ctx is done.
func (s *Server) SetBackups(ctx context.Context, b *backup.Backup) {
	s.backups, s.backupCtx = b, ctx
}

func (s *Server) routesBackups() {
	s.mux.HandleFunc("GET /api/v1/backups", s.admin(s.backupState))
	s.mux.HandleFunc("PUT /api/v1/backups", s.admin(s.setBackups))
	s.mux.HandleFunc("POST /api/v1/backups/run", s.admin(s.runBackup))
}

type backupJSON struct {
	Schedule  string           `json:"schedule"`
	Hour      int              `json:"hour"`
	Keep      int              `json:"keep"`
	Dir       string           `json:"dir"`
	Zone      string           `json:"zone"`
	Running   bool             `json:"running"`
	LastAt    *time.Time       `json:"last_at"`
	LastFile  string           `json:"last_file"`
	LastSize  int64            `json:"last_size"`
	LastError string           `json:"last_error"`
	FailedAt  *time.Time       `json:"failed_at"`
	NextAt    *time.Time       `json:"next_at"`
	Archives  []backup.Archive `json:"archives"`
	// FilesOutside is set when the files are in an external S3 and so are
	// not in the archives.
	FilesOutside bool `json:"files_outside"`
}

func (s *Server) noBackups(w http.ResponseWriter) bool {
	if s.backups == nil {
		writeError(w, http.StatusServiceUnavailable, "backups are not set up on this server")
		return true
	}
	return false
}

func (s *Server) sendBackups(w http.ResponseWriter, r *http.Request) {
	ctx, db := r.Context(), s.store.DB()
	st, err := store.GetBackupSettings(ctx, db)
	if err != nil {
		s.fail(w, err)
		return
	}
	fs, err := store.GetStorage(ctx, db, s.space.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	archives, err := s.backups.List()
	if err != nil {
		s.fail(w, err)
		return
	}
	dir, _ := filepath.Abs(s.backups.Dir)
	zone, _ := time.Now().Zone()
	writeJSON(w, http.StatusOK, backupJSON{
		Schedule: st.Schedule, Hour: st.Hour, Keep: st.Keep, Dir: dir, Zone: zone, Running: s.backups.Running(),
		LastAt: st.LastAt, LastFile: st.LastFile, LastSize: st.LastSize, LastError: st.LastError, FailedAt: st.FailedAt,
		NextAt: backup.Next(st, time.Local), Archives: archives, FilesOutside: fs.Active == store.StorageExternal,
	})
}

func (s *Server) backupState(w http.ResponseWriter, r *http.Request) {
	if s.noBackups(w) {
		return
	}
	s.sendBackups(w, r)
}

func (s *Server) setBackups(w http.ResponseWriter, r *http.Request) {
	if s.noBackups(w) {
		return
	}
	var in struct {
		Schedule string `json:"schedule"`
		Hour     int    `json:"hour"`
		Keep     int    `json:"keep"`
	}
	if !decode(w, r, &in) {
		return
	}
	switch {
	case in.Schedule != store.BackupOff && in.Schedule != store.BackupDaily && in.Schedule != store.BackupWeekly:
		writeError(w, http.StatusBadRequest, "back up daily, weekly or never")
		return
	case in.Hour < 0 || in.Hour > 23:
		writeError(w, http.StatusBadRequest, "the hour is from 0 to 23")
		return
	case in.Keep < 1 || in.Keep > 365:
		writeError(w, http.StatusBadRequest, "keep from 1 to 365 backups")
		return
	}
	if err := store.SetBackupSchedule(r.Context(), s.store.DB(), in.Schedule, in.Hour, in.Keep); err != nil {
		s.fail(w, err)
		return
	}
	if err := s.backups.Prune(in.Keep); err != nil {
		s.fail(w, err)
		return
	}
	detail := in.Schedule
	if in.Schedule != store.BackupOff {
		detail = fmt.Sprintf("%s at %02d:00, keep %d", in.Schedule, in.Hour, in.Keep)
	}
	s.note(r, "", "backups.set", "", detail)
	s.sendBackups(w, r)
}

// runBackup starts a backup and answers at once; the page follows it.
func (s *Server) runBackup(w http.ResponseWriter, r *http.Request) {
	if s.noBackups(w) {
		return
	}
	ctx := s.backupCtx
	if ctx == nil {
		ctx = context.Background()
	}
	if !s.backups.Start(ctx) {
		writeError(w, http.StatusConflict, "a backup is being made already")
		return
	}
	s.note(r, "", "backups.run", "", "")
	s.sendBackups(w, r)
}
