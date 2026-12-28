package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// recoveryStamp cuts a bound to the second and leaves out the zone. Stored times are UTC text with zero to
// nine fraction digits, and every one of them sorts correctly against this prefix.
func recoveryStamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05") }

func (db *DB) recoveryNames(ctx context.Context, query string, args ...any) ([]string, error) {
	// ref: a0d32522efee
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list names with failures: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("store: scan name with failures: %w", err)
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

func recoveryNamesArg(names []string) (string, error) {
	if names == nil {
		names = []string{}
	}
	b, err := json.Marshal(names)
	if err != nil {
		return "", fmt.Errorf("store: encode names: %w", err)
	}
	return string(b), nil
}

const failedRunsInWindow = `status = 'failed' AND COALESCE(finished_at, created_at) >= ? AND COALESCE(finished_at, created_at) < ?`

// FailedPipelineRun is the newest failed run of one pipeline and ref in a window.
type FailedPipelineRun struct {
	ID           string
	PipelineID   string
	PipelineName string
	AppName      string
	Number       int
	Ref          string
	Reason       string
	FailedAt     time.Time
	// Failures counts the failed runs of the pipeline and ref in the window.
	Failures int
}

// FailedPipelineApps names the owners with a run that failed from since up to until.
func (db *DB) FailedPipelineApps(ctx context.Context, since, until time.Time) ([]string, error) {
	return db.recoveryNames(ctx, `SELECT DISTINCT app_name FROM pipeline_runs WHERE `+failedRunsInWindow, recoveryStamp(since), recoveryStamp(until))
}

// ListFailedPipelineRuns returns one row per pipeline and ref of apps, latest failure first. It selects by
// the end of the run, because a rerun keeps the time the run was created.
func (db *DB) ListFailedPipelineRuns(ctx context.Context, apps []string, since, until time.Time, limit int) ([]FailedPipelineRun, error) {
	names, err := recoveryNamesArg(apps)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `
		SELECT f.id, f.pipeline_id, COALESCE(p.name, ''), f.app_name, f.number, f.ref, f.reason, f.failed_at, f.failures
		FROM (
			SELECT id, pipeline_id, app_name, number, ref, reason, COALESCE(finished_at, created_at) AS failed_at,
				ROW_NUMBER() OVER (PARTITION BY pipeline_id, ref ORDER BY number DESC) AS place,
				COUNT(*) OVER (PARTITION BY pipeline_id, ref) AS failures
			FROM pipeline_runs
			WHERE `+failedRunsInWindow+` AND app_name IN (SELECT value FROM json_each(?))
		) f LEFT JOIN pipelines p ON p.id = f.pipeline_id
		WHERE f.place = 1
		ORDER BY f.failed_at DESC, f.id DESC LIMIT ?`, recoveryStamp(since), recoveryStamp(until), names, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list failed pipeline runs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []FailedPipelineRun
	for rows.Next() {
		var r FailedPipelineRun
		var failedAt string
		if err := rows.Scan(&r.ID, &r.PipelineID, &r.PipelineName, &r.AppName, &r.Number, &r.Ref, &r.Reason, &failedAt, &r.Failures); err != nil {
			return nil, fmt.Errorf("store: scan failed pipeline run: %w", err)
		}
		if r.FailedAt, err = time.Parse(time.RFC3339Nano, failedAt); err != nil {
			return nil, fmt.Errorf("store: parse end of pipeline run %q: %w", r.ID, err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// LaterPipelineRunStatus is the status of the newest run of the pipeline on ref after number, "" when there
// is none. Cancelled and skipped runs say nothing about the work, so they are passed over.
func (db *DB) LaterPipelineRunStatus(ctx context.Context, pipelineID, ref string, number int) (string, error) {
	var status string
	err := db.QueryRowContext(ctx, `SELECT status FROM pipeline_runs
		WHERE pipeline_id = ? AND ref = ? AND number > ? AND status NOT IN ('cancelled', 'skipped')
		ORDER BY number DESC LIMIT 1`, pipelineID, ref, number).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: later run of pipeline %q: %w", pipelineID, err)
	}
	return status, nil
}

const deadInWindow = `= 'dead' AND updated_at >= ? AND updated_at < ?`

// DeadInvocationFunctions names the functions with a call that was given up on from since up to until.
func (db *DB) DeadInvocationFunctions(ctx context.Context, since, until time.Time) ([]string, error) {
	return db.recoveryNames(ctx, `SELECT DISTINCT function FROM function_invocations WHERE status `+deadInWindow, recoveryStamp(since), recoveryStamp(until))
}

// ListDeadFunctionInvocations lists the calls to fns that were given up on in the window, latest first.
func (db *DB) ListDeadFunctionInvocations(ctx context.Context, fns []string, since, until time.Time, limit int) ([]FunctionInvocation, error) {
	names, err := recoveryNamesArg(fns)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT `+functionInvocationCols+` FROM function_invocations
		WHERE status `+deadInWindow+` AND function IN (SELECT value FROM json_each(?))
		ORDER BY updated_at DESC, id DESC LIMIT ?`, recoveryStamp(since), recoveryStamp(until), names, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list dead function invocations: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []FunctionInvocation
	for rows.Next() {
		inv, err := scanFunctionInvocation(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan dead function invocation: %w", err)
		}
		out = append(out, inv)
	}
	return out, rows.Err()
}

// ListDeadEventDeliveries lists the deliveries of every webhook that were given up on in the window, latest first.
func (db *DB) ListDeadEventDeliveries(ctx context.Context, since, until time.Time, limit int) ([]EventWebhookDelivery, error) {
	return db.queryEventDeliveries(ctx, `WHERE state `+deadInWindow+` ORDER BY updated_at DESC, id DESC LIMIT ?`,
		recoveryStamp(since), recoveryStamp(until), limit)
}

// An attempt that started before the window can end in it, and one still marked running may be a casualty.
const backupsSince = `(started_at >= ?1 OR finished_at >= ?1 OR status = 'running')`

// BackupOwnersSince names the apps and databases with a backup attempt since a time.
func (db *DB) BackupOwnersSince(ctx context.Context, since time.Time) (apps, databases []string, err error) {
	at := recoveryStamp(since)
	if apps, err = db.recoveryNames(ctx, `SELECT DISTINCT service_name FROM backup_history WHERE service_name != '' AND `+backupsSince, at); err != nil {
		return nil, nil, err
	}
	databases, err = db.recoveryNames(ctx, `SELECT DISTINCT database_name FROM backup_history WHERE database_name != '' AND `+backupsSince, at)
	return apps, databases, err
}

// ListBackupHistorySince lists the backup attempts of apps and databases since a time, newest start first.
func (db *DB) ListBackupHistorySince(ctx context.Context, apps, databases []string, since time.Time, limit int) ([]BackupHistory, error) {
	appNames, err := recoveryNamesArg(apps)
	if err != nil {
		return nil, err
	}
	databaseNames, err := recoveryNamesArg(databases)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `
		SELECT id, database_name, resource_kind, service_name, volume_name, target_id, object_key, size_bytes, status, error, started_at, finished_at, checksum_sha256, codec, manifest_digest, manifest_files, manifest_bytes, instance_id, empty
		FROM backup_history
		WHERE `+backupsSince+` AND (
			(service_name != '' AND service_name IN (SELECT value FROM json_each(?2)))
			OR (service_name = '' AND database_name IN (SELECT value FROM json_each(?3))))
		ORDER BY started_at DESC, id DESC LIMIT ?4`, recoveryStamp(since), appNames, databaseNames, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list backup history since: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out, err := scanBackupHistoryRows(rows)
	if err != nil {
		return nil, fmt.Errorf("store: list backup history since: %w", err)
	}
	return out, nil
}
