package store

import (
	"context"
	"time"
)

const (
	BackupOff    = "off"
	BackupDaily  = "daily"
	BackupWeekly = "weekly"
)

type BackupSettings struct {
	Schedule  string
	Hour      int
	Keep      int
	Since     time.Time
	LastAt    *time.Time
	LastFile  string
	LastSize  int64
	LastError string
	FailedAt  *time.Time
}

func GetBackupSettings(ctx context.Context, db DB) (*BackupSettings, error) {
	var b BackupSettings
	err := db.QueryRow(ctx, `
		SELECT schedule, hour, keep, since, last_at, last_file, last_size, last_error, failed_at FROM backup_settings`).Scan(
		&b.Schedule, &b.Hour, &b.Keep, &b.Since, &b.LastAt, &b.LastFile, &b.LastSize, &b.LastError, &b.FailedAt)
	return &b, err
}

// SetBackupSchedule changes when backups are made; the next one is counted
// from now if none was made yet.
func SetBackupSchedule(ctx context.Context, db DB, schedule string, hour, keep int) error {
	_, err := db.Exec(ctx, `UPDATE backup_settings SET schedule = $1, hour = $2, keep = $3, since = now()`, schedule, hour, keep)
	return err
}

func BackupMade(ctx context.Context, db DB, file string, size int64) error {
	_, err := db.Exec(ctx, `
		UPDATE backup_settings SET last_at = now(), last_file = $1, last_size = $2, last_error = '', failed_at = NULL`,
		file, size)
	return err
}

func BackupFailed(ctx context.Context, db DB, msg string) error {
	_, err := db.Exec(ctx, `UPDATE backup_settings SET last_error = $1, failed_at = now()`, msg)
	return err
}
