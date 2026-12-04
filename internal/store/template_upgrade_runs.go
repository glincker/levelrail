package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Template upgrade run states the store itself needs; the API defines the finished outcomes.
const (
	TemplateUpgradeStateWatching    = "watching"
	TemplateUpgradeStateInterrupted = "interrupted"
)

// TemplateUpgradeInterruptedMessage claims nothing about the outcome, which nobody observed.
const TemplateUpgradeInterruptedMessage = "the control plane restarted while this upgrade was in progress: the outcome was not checked and no rollback ran, so check the app and its compose history"

// ErrTemplateUpgradeRunNotFound is returned when an app has no recorded upgrade run.
var ErrTemplateUpgradeRunNotFound = errors.New("store: template upgrade run not found")

// TemplateUpgradeRun is one recorded apply of a catalog template upgrade.
type TemplateUpgradeRun struct {
	ID               int64
	AppID            string
	State            string
	Message          string
	FromRevision     int
	ToRevision       int
	RollbackRevision int
	StartedAt        string
	FinishedAt       string
}

const templateUpgradeRunColumns = `id, app_id, state, message, from_revision, to_revision, rollback_revision, started_at, finished_at`

func scanTemplateUpgradeRun(scan func(dest ...any) error) (TemplateUpgradeRun, error) {
	// ref: 9fa2e10df049
	var r TemplateUpgradeRun
	err := scan(&r.ID, &r.AppID, &r.State, &r.Message, &r.FromRevision, &r.ToRevision, &r.RollbackRevision, &r.StartedAt, &r.FinishedAt)
	return r, err
}

// StartTemplateUpgradeRun records a run and drops the app's oldest finished runs beyond keep.
func (db *DB) StartTemplateUpgradeRun(ctx context.Context, r TemplateUpgradeRun, keep int) (int64, error) {
	res, err := db.ExecContext(ctx, `
		INSERT INTO template_upgrade_runs (app_id, state, message, from_revision, to_revision, rollback_revision, started_at, finished_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, r.AppID, r.State, r.Message, r.FromRevision, r.ToRevision, r.RollbackRevision, r.StartedAt, r.FinishedAt)
	if err != nil {
		return 0, fmt.Errorf("store: start template upgrade run for %q: %w", r.AppID, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("store: template upgrade run id for %q: %w", r.AppID, err)
	}
	if keep < 1 {
		keep = 1
	}
	if _, err := db.ExecContext(ctx, `
		DELETE FROM template_upgrade_runs WHERE app_id = ?1 AND state != ?2 AND id NOT IN (
			SELECT id FROM template_upgrade_runs WHERE app_id = ?1 ORDER BY id DESC LIMIT ?3)
	`, r.AppID, TemplateUpgradeStateWatching, keep); err != nil {
		return id, fmt.Errorf("store: prune template upgrade runs of %q: %w", r.AppID, err)
	}
	return id, nil
}

// UpdateTemplateUpgradeRun stores the progress of a run; a run deleted meanwhile stays deleted.
func (db *DB) UpdateTemplateUpgradeRun(ctx context.Context, r TemplateUpgradeRun) error {
	if _, err := db.ExecContext(ctx, `
		UPDATE template_upgrade_runs SET state = ?, message = ?, to_revision = ?, rollback_revision = ?, finished_at = ? WHERE id = ?
	`, r.State, r.Message, r.ToRevision, r.RollbackRevision, r.FinishedAt, r.ID); err != nil {
		return fmt.Errorf("store: update template upgrade run %d: %w", r.ID, err)
	}
	return nil
}

// LatestTemplateUpgradeRun returns the newest run of one app.
func (db *DB) LatestTemplateUpgradeRun(ctx context.Context, appID string) (TemplateUpgradeRun, error) {
	r, err := scanTemplateUpgradeRun(db.QueryRowContext(ctx,
		`SELECT `+templateUpgradeRunColumns+` FROM template_upgrade_runs WHERE app_id = ? ORDER BY id DESC LIMIT 1`, appID).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return TemplateUpgradeRun{}, ErrTemplateUpgradeRunNotFound
	}
	if err != nil {
		return TemplateUpgradeRun{}, fmt.Errorf("store: latest template upgrade run of %q: %w", appID, err)
	}
	return r, nil
}

// LatestTemplateUpgradeRuns returns the newest run of every app, newest first.
func (db *DB) LatestTemplateUpgradeRuns(ctx context.Context) ([]TemplateUpgradeRun, error) {
	return db.queryTemplateUpgradeRuns(ctx, `WHERE id IN (SELECT MAX(id) FROM template_upgrade_runs GROUP BY app_id) ORDER BY id DESC`)
}

// InterruptTemplateUpgradeRuns closes every run a previous process left watching and returns them.
// Run once at boot, before any new upgrade can start. Safe to repeat.
func (db *DB) InterruptTemplateUpgradeRuns(ctx context.Context, now time.Time) ([]TemplateUpgradeRun, error) {
	left, err := db.queryTemplateUpgradeRuns(ctx, `WHERE state = ? ORDER BY id`, TemplateUpgradeStateWatching)
	if err != nil || len(left) == 0 {
		return nil, err
	}
	finished := now.UTC().Format(time.RFC3339)
	for i := range left {
		left[i].State, left[i].Message, left[i].FinishedAt = TemplateUpgradeStateInterrupted, TemplateUpgradeInterruptedMessage, finished
		if err := db.UpdateTemplateUpgradeRun(ctx, left[i]); err != nil {
			return left[:i], err
		}
	}
	return left, nil
}

func (db *DB) queryTemplateUpgradeRuns(ctx context.Context, where string, args ...any) ([]TemplateUpgradeRun, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+templateUpgradeRunColumns+` FROM template_upgrade_runs `+where, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list template upgrade runs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []TemplateUpgradeRun
	for rows.Next() {
		r, err := scanTemplateUpgradeRun(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan template upgrade run: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list template upgrade runs: %w", err)
	}
	return out, nil
}
