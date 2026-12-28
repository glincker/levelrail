package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Scheduled deploy kinds and statuses. pending is the only state a
// scheduled deploy can be canceled from; running is the claim a scanner
// takes before executing, so a restart can never fire it twice.
const (
	ScheduledDeployKindImage = "image"
	ScheduledDeployKindGit   = "git"
	// ScheduledDeployKindPromote moves SourceApp's pinned image onto ServiceName.
	ScheduledDeployKindPromote = "promote"

	ScheduledDeployPending         = "pending"
	ScheduledDeployRunning         = "running"
	ScheduledDeployFired           = "fired"
	ScheduledDeployPendingApproval = "pending_approval"
	ScheduledDeploySkippedFreeze   = "skipped_freeze"
	ScheduledDeployMissed          = "missed"
	ScheduledDeployCanceled        = "canceled"
	ScheduledDeployFailed          = "failed"

	scheduledDeployIDPrefix = "sdep_"
)

var (
	// ErrScheduledDeployNotFound is returned when no scheduled deploy has the id.
	ErrScheduledDeployNotFound = errors.New("store: scheduled deploy not found")
	// ErrScheduledDeployNotPending is returned when a cancel or claim finds the deploy already past pending.
	ErrScheduledDeployNotPending = errors.New("store: scheduled deploy is not pending")
	// ErrScheduledDeployChanged is returned when an edit was based on an older version of the row.
	ErrScheduledDeployChanged = errors.New("store: scheduled deploy changed since it was read")
)

// ScheduledDeploy is one one-shot deploy to run at RunAt.
type ScheduledDeploy struct {
	ID            string
	ServiceName   string
	Kind          string
	Image         string
	Ref           string
	RunAt         time.Time
	Status        string
	Reason        string
	ApprovalID    string
	CreatedByType string
	CreatedBy     string
	CreatedByName string
	CreatedAt     time.Time
	UpdatedAt     time.Time
	FinishedAt    *time.Time

	// Promotion fields, empty for the other kinds. PromoteEnv is the env diff the
	// requester saw, cleared once the row is terminal and never sent to clients.
	SourceApp     string
	EnvironmentID string
	ReleaseID     string
	IncludeEnv    bool
	PromoteEnv    string
	BatchID       string
}

// NewScheduledDeployID mints an opaque scheduled deploy id.
func NewScheduledDeployID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("store: mint scheduled deploy id: %w", err)
	}
	return scheduledDeployIDPrefix + hex.EncodeToString(b[:]), nil
}

const scheduledDeployColumns = `id, service_name, kind, image, ref, run_at, status, reason, approval_id,
	created_by_type, created_by, created_by_name, created_at, updated_at, finished_at,
	source_app, environment_id, release_id, include_env, promote_env, batch_id`

func scanScheduledDeploy(scan func(dest ...any) error) (*ScheduledDeploy, error) {
	var d ScheduledDeploy
	var runAt, created, updated string
	var finished sql.NullString
	if err := scan(&d.ID, &d.ServiceName, &d.Kind, &d.Image, &d.Ref, &runAt, &d.Status, &d.Reason, &d.ApprovalID,
		&d.CreatedByType, &d.CreatedBy, &d.CreatedByName, &created, &updated, &finished,
		&d.SourceApp, &d.EnvironmentID, &d.ReleaseID, &d.IncludeEnv, &d.PromoteEnv, &d.BatchID); err != nil {
		return nil, err
	}
	var err error
	if d.RunAt, err = time.Parse(time.RFC3339Nano, runAt); err != nil {
		return nil, fmt.Errorf("parse run_at: %w", err)
	}
	if d.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil {
		return nil, fmt.Errorf("parse created_at: %w", err)
	}
	if d.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated); err != nil {
		return nil, fmt.Errorf("parse updated_at: %w", err)
	}
	if d.FinishedAt, err = parseNullableTime(finished, "finished_at"); err != nil {
		return nil, err
	}
	return &d, nil
}

// Fixed-width so SQL string comparison of run_at orders correctly.
func tsString(t time.Time) string { return t.UTC().Format(appEventTimeFormat) }

// CreateScheduledDeploy inserts d as pending, minting its id and timestamps.
func (db *DB) CreateScheduledDeploy(ctx context.Context, d ScheduledDeploy) (ScheduledDeploy, error) {
	if d.ID == "" {
		id, err := NewScheduledDeployID()
		if err != nil {
			return ScheduledDeploy{}, err
		}
		d.ID = id
	}
	now := time.Now().UTC()
	d.Status, d.CreatedAt, d.UpdatedAt = ScheduledDeployPending, now, now
	_, err := db.ExecContext(ctx, `
		INSERT INTO scheduled_deploys (`+scheduledDeployColumns+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, ?, ?, ?, ?, ?, ?)
	`, d.ID, d.ServiceName, d.Kind, d.Image, d.Ref, tsString(d.RunAt), d.Status, d.Reason, d.ApprovalID,
		d.CreatedByType, d.CreatedBy, d.CreatedByName, tsString(now), tsString(now),
		d.SourceApp, d.EnvironmentID, d.ReleaseID, d.IncludeEnv, d.PromoteEnv, d.BatchID)
	if err != nil {
		return ScheduledDeploy{}, fmt.Errorf("store: create scheduled deploy for %q: %w", d.ServiceName, err)
	}
	return d, nil
}

// GetScheduledDeploy returns one scheduled deploy of serviceName by id.
func (db *DB) GetScheduledDeploy(ctx context.Context, serviceName, id string) (*ScheduledDeploy, error) {
	row := db.QueryRowContext(ctx, `SELECT `+scheduledDeployColumns+` FROM scheduled_deploys WHERE id = ? AND service_name = ?`, id, serviceName)
	d, err := scanScheduledDeploy(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrScheduledDeployNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get scheduled deploy %q: %w", id, err)
	}
	return d, nil
}

// ListScheduledDeploys lists serviceName's scheduled deploys (every app when
// empty), soonest run_at first among pending ones. statuses filters when non-empty.
func (db *DB) ListScheduledDeploys(ctx context.Context, serviceName string, statuses []string, limit int) ([]ScheduledDeploy, error) {
	q := `SELECT ` + scheduledDeployColumns + ` FROM scheduled_deploys WHERE 1=1`
	var args []any
	if serviceName != "" {
		q += ` AND service_name = ?`
		args = append(args, serviceName)
	}
	if len(statuses) > 0 {
		q += ` AND status IN (?` + strings.Repeat(`,?`, len(statuses)-1) + `)`
		for _, s := range statuses {
			args = append(args, s)
		}
	}
	q += ` ORDER BY run_at DESC, id DESC`
	if limit > 0 {
		q += ` LIMIT ?`
		args = append(args, limit)
	}
	return db.queryScheduledDeploys(ctx, q, args...)
}

// ListDueScheduledDeploys returns pending deploys whose run_at is at or before now,
// plus running ones claimed before staleBefore (a crash between claim and finish).
func (db *DB) ListDueScheduledDeploys(ctx context.Context, now, staleBefore time.Time) ([]ScheduledDeploy, error) {
	return db.queryScheduledDeploys(ctx, `SELECT `+scheduledDeployColumns+` FROM scheduled_deploys
		WHERE (status = ? AND run_at <= ?) OR (status = ? AND updated_at <= ?)
		ORDER BY run_at, id`,
		ScheduledDeployPending, tsString(now), ScheduledDeployRunning, tsString(staleBefore))
}

func (db *DB) queryScheduledDeploys(ctx context.Context, q string, args ...any) ([]ScheduledDeploy, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list scheduled deploys: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ScheduledDeploy
	for rows.Next() {
		d, err := scanScheduledDeploy(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan scheduled deploy: %w", err)
		}
		out = append(out, *d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate scheduled deploys: %w", err)
	}
	return out, nil
}

// ClaimScheduledDeploy moves a pending deploy to running; ErrScheduledDeployNotPending
// means a cancel, an edit or another tick got there first. seen is the UpdatedAt of the
// row the caller will run, so an edit made after it was listed is never skipped.
func (db *DB) ClaimScheduledDeploy(ctx context.Context, id string, seen, at time.Time) error {
	return db.transitionScheduledDeploy(ctx, id, ScheduledDeployPending, ScheduledDeployRunning, "", "", seen, at, false)
}

// RequeueScheduledDeploy puts a claimed deploy that could not start back to pending.
func (db *DB) RequeueScheduledDeploy(ctx context.Context, id string, at time.Time) error {
	return db.transitionScheduledDeploy(ctx, id, ScheduledDeployRunning, ScheduledDeployPending, "", "", time.Time{}, at, false)
}

// CancelScheduledDeploy cancels a pending deploy of serviceName.
func (db *DB) CancelScheduledDeploy(ctx context.Context, serviceName, id string, at time.Time) (*ScheduledDeploy, error) {
	d, err := db.GetScheduledDeploy(ctx, serviceName, id)
	if err != nil {
		return nil, err
	}
	if err := db.transitionScheduledDeploy(ctx, id, ScheduledDeployPending, ScheduledDeployCanceled, "canceled before it ran", "", time.Time{}, at, true); err != nil {
		return nil, err
	}
	return db.GetScheduledDeploy(ctx, d.ServiceName, id)
}

// ScheduledDeployEdit is a change to a pending deploy. A zero RunAt keeps the
// time and an empty Kind keeps the target. The editor becomes the requester.
type ScheduledDeployEdit struct {
	// Seen is the UpdatedAt of the row the edit was based on.
	Seen          time.Time
	RunAt         time.Time
	Kind          string
	Image         string
	Ref           string
	CreatedByType string
	CreatedBy     string
	CreatedByName string
}

// UpdateScheduledDeploy edits a pending, not yet due image or git deploy in one
// conditional update. A due row may already be held by the runner, so it is refused.
func (db *DB) UpdateScheduledDeploy(ctx context.Context, serviceName, id string, e ScheduledDeployEdit, at time.Time) (*ScheduledDeploy, error) {
	runAt := ""
	if !e.RunAt.IsZero() {
		runAt = tsString(e.RunAt)
	}
	res, err := db.ExecContext(ctx, `
		UPDATE scheduled_deploys
		SET run_at = CASE WHEN ? = '' THEN run_at ELSE ? END,
		    kind = CASE WHEN ? = '' THEN kind ELSE ? END,
		    image = CASE WHEN ? = '' THEN image ELSE ? END,
		    ref = CASE WHEN ? = '' THEN ref ELSE ? END,
		    created_by_type = ?, created_by = ?, created_by_name = ?, updated_at = ?
		WHERE id = ? AND service_name = ? AND status = ? AND kind <> ? AND run_at > ? AND updated_at = ?
	`, runAt, runAt, e.Kind, e.Kind, e.Kind, e.Image, e.Kind, e.Ref,
		e.CreatedByType, e.CreatedBy, e.CreatedByName, tsString(at),
		id, serviceName, ScheduledDeployPending, ScheduledDeployKindPromote, tsString(at), tsString(e.Seen))
	if err != nil {
		return nil, fmt.Errorf("store: update scheduled deploy %q: %w", id, err)
	}
	n, _ := res.RowsAffected()
	d, err := db.GetScheduledDeploy(ctx, serviceName, id)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		if d.Status == ScheduledDeployPending && d.Kind != ScheduledDeployKindPromote && d.RunAt.After(at) {
			return nil, ErrScheduledDeployChanged
		}
		return nil, ErrScheduledDeployNotPending
	}
	return d, nil
}

// FinishScheduledDeploy records the terminal status of a deploy this process claimed.
func (db *DB) FinishScheduledDeploy(ctx context.Context, id, status, reason, approvalID string, at time.Time) error {
	return db.transitionScheduledDeploy(ctx, id, ScheduledDeployRunning, status, reason, approvalID, time.Time{}, at, true)
}

// transitionScheduledDeploy moves a row between statuses. A non zero seen also requires that UpdatedAt.
func (db *DB) transitionScheduledDeploy(ctx context.Context, id, from, to, reason, approvalID string, seen, at time.Time, finish bool) error {
	version := ""
	if !seen.IsZero() {
		version = tsString(seen)
	}
	finished := any(nil)
	if finish {
		finished = tsString(at)
	}
	res, err := db.ExecContext(ctx, `
		UPDATE scheduled_deploys
		SET status = ?, reason = CASE WHEN ? = '' THEN reason ELSE ? END,
		    approval_id = CASE WHEN ? = '' THEN approval_id ELSE ? END,
		    updated_at = ?, finished_at = COALESCE(?, finished_at),
		    promote_env = CASE WHEN ? THEN '' ELSE promote_env END
		WHERE id = ? AND status = ? AND (? = '' OR updated_at = ?)
	`, to, reason, reason, approvalID, approvalID, tsString(at), finished, finish, id, from, version, version)
	if err != nil {
		return fmt.Errorf("store: move scheduled deploy %q to %s: %w", id, to, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrScheduledDeployNotPending
	}
	return nil
}
