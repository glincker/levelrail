package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// HubJob is one unfinished job of an active pipeline run, without logs or definitions.
type HubJob struct {
	RunID     string
	Key       string
	NodeID    string
	Status    string
	Reason    string
	StartedAt *time.Time
}

// HubRun is one active pipeline run.
type HubRun struct {
	ID        string
	AppName   string
	Pipeline  string
	Number    int
	Status    string
	Reason    string
	HoldState string
	CreatedAt time.Time
}

const hubRunCols = `r.id, r.app_name, COALESCE(p.name, ''), r.number, r.status, r.reason, r.hold_state, r.created_at`

const hubRunFrom = ` FROM pipeline_runs r LEFT JOIN pipelines p ON p.id = r.pipeline_id WHERE `

const hubActiveRuns = `r.status IN ('queued', 'running', 'waiting_approval')`

// ListHubDeployAttempts returns unfinished deploy attempts, oldest first, from the read pool.
func (db *DB) ListHubDeployAttempts(ctx context.Context, limit int) ([]DeployAttempt, error) {
	// ref: fcbca90b3361
	return db.hubAttempts(ctx, "active", `status IN (?, ?, ?, ?) ORDER BY started_at ASC, id ASC LIMIT ?`,
		DeployAttemptStatusQueued, DeployAttemptStatusRunning, DeployAttemptStatusHeld, DeployAttemptStatusAwaitingApproval, limit)
}

func (db *DB) hubAttempts(ctx context.Context, what, where string, args ...any) ([]DeployAttempt, error) {
	rows, err := db.reader().QueryContext(ctx, `SELECT `+deployAttemptColumns+` FROM deploy_attempts WHERE `+where, args...) //nolint:gosec // where is a package-internal constant clause
	if err != nil {
		return nil, fmt.Errorf("store: list %s hub deploy attempts: %w", what, err)
	}
	defer func() { _ = rows.Close() }()
	var out []DeployAttempt
	for rows.Next() {
		a, err := scanDeployAttempt(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan %s hub deploy attempt: %w", what, err)
		}
		out = append(out, *a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate %s hub deploy attempts: %w", what, err)
	}
	return out, nil
}

// ListHubActiveRuns returns queued, running and approval-waiting pipeline runs, oldest first.
func (db *DB) ListHubActiveRuns(ctx context.Context, limit int) ([]HubRun, error) {
	return db.hubRuns(ctx, hubActiveRuns+` ORDER BY r.created_at ASC, r.id ASC LIMIT ?`, limit)
}

func (db *DB) hubRuns(ctx context.Context, where string, args ...any) ([]HubRun, error) {
	rows, err := db.reader().QueryContext(ctx, `SELECT `+hubRunCols+hubRunFrom+where, args...) //nolint:gosec // where is a package-internal constant clause
	if err != nil {
		return nil, fmt.Errorf("store: list hub pipeline runs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []HubRun
	for rows.Next() {
		var r HubRun
		var created string
		if err := rows.Scan(&r.ID, &r.AppName, &r.Pipeline, &r.Number, &r.Status, &r.Reason, &r.HoldState, &created); err != nil {
			return nil, fmt.Errorf("store: scan hub pipeline run: %w", err)
		}
		if r.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil {
			return nil, fmt.Errorf("store: parse hub run created_at: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ListHubActiveJobs returns the unfinished jobs of the named active pipeline runs.
func (db *DB) ListHubActiveJobs(ctx context.Context, runIDs []string) ([]HubJob, error) {
	if len(runIDs) == 0 {
		return nil, nil
	}
	ids, err := json.Marshal(runIDs)
	if err != nil {
		return nil, fmt.Errorf("store: marshal hub run ids: %w", err)
	}
	rows, err := db.reader().QueryContext(ctx, `
		SELECT j.run_id, j.job_key, j.node_id, j.status, j.reason, j.started_at
		FROM pipeline_jobs j JOIN pipeline_runs r ON r.id = j.run_id
		WHERE j.run_id IN (SELECT value FROM json_each(?)) AND `+hubActiveRuns+` AND j.status IN ('queued', 'pending', 'running', 'waiting_approval')
		ORDER BY j.rowid`, string(ids))
	if err != nil {
		return nil, fmt.Errorf("store: list hub pipeline jobs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []HubJob
	for rows.Next() {
		var j HubJob
		var started sql.NullString
		if err := rows.Scan(&j.RunID, &j.Key, &j.NodeID, &j.Status, &j.Reason, &started); err != nil {
			return nil, fmt.Errorf("store: scan hub pipeline job: %w", err)
		}
		if j.StartedAt, err = parseTimePtr(started); err != nil {
			return nil, fmt.Errorf("store: parse hub job started_at: %w", err)
		}
		out = append(out, j)
	}
	return out, rows.Err()
}
