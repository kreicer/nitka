package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// Draft is the shared unpublished version of a page: a Yjs document kept as a
// log of updates. Gen names this draft; User is the last editor ("" if that
// user has left the space). Content is the last JSON snapshot, if any.
type Draft struct {
	Gen        string          `json:"gen"`
	BaseCommit string          `json:"base_commit"`
	Content    json.RawMessage `json:"content"`
	UpdatedAt  time.Time       `json:"updated_at"`
	User       string          `json:"user"`
}

type DraftUpdate struct {
	Seq  int64
	Data []byte
}

func GetDraft(ctx context.Context, db DB, space int64, pageID string) (*Draft, error) {
	return scanDraft(db.QueryRow(ctx, `
		SELECT d.gen, d.base_commit, d.content, d.updated_at, COALESCE(u.login, '')
		FROM drafts d LEFT JOIN users u ON u.id = d.user_id
		WHERE d.space_id = $1 AND d.page_id = $2`, space, pageID))
}

// LockDraft is GetDraft that locks the row until the transaction ends.
func LockDraft(ctx context.Context, db DB, space int64, pageID string) (*Draft, error) {
	return scanDraft(db.QueryRow(ctx, `
		SELECT d.gen, d.base_commit, d.content, d.updated_at, ''
		FROM drafts d WHERE d.space_id = $1 AND d.page_id = $2 FOR UPDATE`, space, pageID))
}

func scanDraft(row pgx.Row) (*Draft, error) {
	var d Draft
	err := row.Scan(&d.Gen, &d.BaseCommit, &d.Content, &d.UpdatedAt, &d.User)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &d, err
}

// CreateDraft starts the draft of a page on top of base and returns its gen,
// or "" if the page already has a draft.
func CreateDraft(ctx context.Context, db DB, space int64, pageID, login, base string) (string, error) {
	var gen string
	err := db.QueryRow(ctx, `
		INSERT INTO drafts (space_id, page_id, user_id, base_commit)
		VALUES ($1, $2, (SELECT id FROM users WHERE login = $3), $4)
		ON CONFLICT (space_id, page_id) DO NOTHING
		RETURNING gen`, space, pageID, login, base).Scan(&gen)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return gen, err
}

// AppendDraftUpdate adds a Yjs update to the log and returns its number.
func AppendDraftUpdate(ctx context.Context, db DB, space int64, pageID, login string, data []byte) (int64, error) {
	var seq int64
	if err := db.QueryRow(ctx, `INSERT INTO draft_updates (space_id, page_id, data) VALUES ($1, $2, $3) RETURNING seq`,
		space, pageID, data).Scan(&seq); err != nil {
		return 0, err
	}
	_, err := db.Exec(ctx, `
		UPDATE drafts SET user_id = (SELECT id FROM users WHERE login = $3), updated_at = now()
		WHERE space_id = $1 AND page_id = $2`, space, pageID, login)
	return seq, err
}

// DraftUpdates lists the log of a draft after seq, oldest first.
func DraftUpdates(ctx context.Context, db DB, space int64, pageID string, after int64) ([]DraftUpdate, error) {
	rows, err := db.Query(ctx, `
		SELECT seq, data FROM draft_updates WHERE space_id = $1 AND page_id = $2 AND seq > $3 ORDER BY seq`,
		space, pageID, after)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (DraftUpdate, error) {
		var u DraftUpdate
		err := r.Scan(&u.Seq, &u.Data)
		return u, err
	})
}

// LastDraftSeq is the number of the newest update of a draft, 0 if none.
func LastDraftSeq(ctx context.Context, db DB, space int64, pageID string) (int64, error) {
	var seq int64
	err := db.QueryRow(ctx, `SELECT COALESCE(max(seq), 0) FROM draft_updates WHERE space_id = $1 AND page_id = $2`,
		space, pageID).Scan(&seq)
	return seq, err
}

// CompactDraft replaces the updates up to seq with state, which holds them all.
func CompactDraft(ctx context.Context, db DB, space int64, pageID string, upTo int64, state []byte) error {
	if _, err := db.Exec(ctx, `DELETE FROM draft_updates WHERE space_id = $1 AND page_id = $2 AND seq <= $3`,
		space, pageID, upTo); err != nil {
		return err
	}
	_, err := db.Exec(ctx, `INSERT INTO draft_updates (seq, space_id, page_id, data) VALUES ($3, $1, $2, $4)`,
		space, pageID, upTo, state)
	return err
}

func SetDraftContent(ctx context.Context, db DB, space int64, pageID string, content json.RawMessage) error {
	_, err := db.Exec(ctx, `UPDATE drafts SET content = $3 WHERE space_id = $1 AND page_id = $2`, space, pageID, content)
	return err
}

// WriteDraftContent replaces the snapshot of a draft that has no log, one an
// AI agent writes, and notes who wrote it.
func WriteDraftContent(ctx context.Context, db DB, space int64, pageID, login string, content json.RawMessage) error {
	_, err := db.Exec(ctx, `
		UPDATE drafts SET content = $4, user_id = (SELECT id FROM users WHERE login = $3), updated_at = now()
		WHERE space_id = $1 AND page_id = $2`, space, pageID, login, content)
	return err
}

func SetDraftBase(ctx context.Context, db DB, space int64, pageID, base string) error {
	_, err := db.Exec(ctx, `UPDATE drafts SET base_commit = $3 WHERE space_id = $1 AND page_id = $2`, space, pageID, base)
	return err
}

// DeleteDraft drops the draft of a page with its log, for everyone.
func DeleteDraft(ctx context.Context, db DB, space int64, pageID string) error {
	_, err := db.Exec(ctx, `DELETE FROM drafts WHERE space_id = $1 AND page_id = $2`, space, pageID)
	return err
}

// DraftEditors maps pages that have a draft to their last editor.
func DraftEditors(ctx context.Context, db DB, space int64) (map[string]string, error) {
	rows, err := db.Query(ctx, `
		SELECT d.page_id, COALESCE(u.login, '') FROM drafts d LEFT JOIN users u ON u.id = d.user_id
		WHERE d.space_id = $1`, space)
	if err != nil {
		return nil, err
	}
	res := map[string]string{}
	var id, login string
	_, err = pgx.ForEachRow(rows, []any{&id, &login}, func() error {
		res[id] = login
		return nil
	})
	return res, err
}

type Conflict struct {
	BaseCommit   string          `json:"base_commit"`
	TheirsCommit string          `json:"theirs_commit"`
	Ours         json.RawMessage `json:"ours"`
	Fields       []string        `json:"fields"`
	Body         bool            `json:"body"`
	CreatedAt    time.Time       `json:"created_at"`
}

func PutConflict(ctx context.Context, db DB, space int64, pageID string, user int64, c *Conflict) error {
	fields := c.Fields
	if fields == nil {
		fields = []string{}
	}
	_, err := db.Exec(ctx, `
		INSERT INTO conflicts (space_id, page_id, user_id, base_commit, theirs_commit, ours, fields, body)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (space_id, page_id, user_id) DO UPDATE SET
			base_commit = EXCLUDED.base_commit, theirs_commit = EXCLUDED.theirs_commit, ours = EXCLUDED.ours,
			fields = EXCLUDED.fields, body = EXCLUDED.body, created_at = now()`,
		space, pageID, user, c.BaseCommit, c.TheirsCommit, c.Ours, fields, c.Body)
	return err
}

func GetConflict(ctx context.Context, db DB, space int64, pageID string, user int64) (*Conflict, error) {
	var c Conflict
	err := db.QueryRow(ctx, `
		SELECT base_commit, theirs_commit, ours, fields, body, created_at FROM conflicts
		WHERE space_id = $1 AND page_id = $2 AND user_id = $3`, space, pageID, user).
		Scan(&c.BaseCommit, &c.TheirsCommit, &c.Ours, &c.Fields, &c.Body, &c.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &c, err
}

func DeleteConflict(ctx context.Context, db DB, space int64, pageID string, user int64) error {
	_, err := db.Exec(ctx, `DELETE FROM conflicts WHERE space_id = $1 AND page_id = $2 AND user_id = $3`, space, pageID, user)
	return err
}
