package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

type AuditEntry struct {
	ID     int64     `json:"id"`
	At     time.Time `json:"at"`
	Actor  string    `json:"actor"`
	Action string    `json:"action"`
	Target string    `json:"target"`
	Detail string    `json:"detail"`
	IP     string    `json:"ip"`
}

func AddAudit(ctx context.Context, db DB, space int64, e AuditEntry) error {
	_, err := db.Exec(ctx, `INSERT INTO audit_log (space_id, actor, action, target, detail, ip) VALUES ($1, $2, $3, $4, $5, $6)`,
		space, e.Actor, e.Action, e.Target, e.Detail, e.IP)
	return err
}

// AuditLog returns up to limit entries older than before (0 for the newest),
// newest first, of one actor or target when who is set.
func AuditLog(ctx context.Context, db DB, space int64, who string, before int64, limit int) ([]AuditEntry, error) {
	rows, err := db.Query(ctx, `
		SELECT id, at, actor, action, target, detail, ip FROM audit_log
		WHERE space_id = $1 AND ($2 = '' OR actor = $2 OR target = $2) AND ($3 = 0 OR id < $3)
		ORDER BY id DESC LIMIT $4`, space, who, before, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[AuditEntry])
}

// AuditDays returns the days the log is kept, or nil when it is kept forever.
func AuditDays(ctx context.Context, db DB, space int64) (*int, error) {
	var days *int
	err := db.QueryRow(ctx, `SELECT audit_days FROM spaces WHERE id = $1`, space).Scan(&days)
	return days, err
}

func SetAuditDays(ctx context.Context, db DB, space int64, days *int) error {
	_, err := db.Exec(ctx, `UPDATE spaces SET audit_days = $2 WHERE id = $1`, space, days)
	return err
}

// PruneAudit deletes the entries older than the space keeps.
func PruneAudit(ctx context.Context, db DB, space int64) error {
	_, err := db.Exec(ctx, `
		DELETE FROM audit_log l USING spaces s
		WHERE l.space_id = $1 AND s.id = l.space_id AND s.audit_days IS NOT NULL
		AND l.at < now() - make_interval(days => s.audit_days)`, space)
	return err
}
