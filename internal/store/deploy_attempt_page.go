package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// deployAttemptLightColumns is deployAttemptColumns without the config
// snapshot, which the history list never reads and is the widest column.
var deployAttemptLightColumns = strings.Replace(deployAttemptColumns, "config_snapshot", "'' AS config_snapshot", 1)

// DeployAttemptKey is a keyset position in (started_at, id) order.
type DeployAttemptKey struct {
	StartedAt string // RFC3339Nano, as stored
	ID        string
}

func (db *DB) queryLightAttempts(ctx context.Context, what, query string, args ...any) ([]DeployAttempt, error) {
	// ref: de8917f21f97
	rows, err := db.reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: %s: %w", what, err)
	}
	defer func() { _ = rows.Close() }()
	var out []DeployAttempt
	for rows.Next() {
		a, err := scanDeployAttempt(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: %s: scan: %w", what, err)
		}
		out = append(out, *a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: %s: iterate: %w", what, err)
	}
	return out, nil
}

// LatestDeployAttempt returns the newest attempt for serviceName without its
// snapshot, or ErrDeployAttemptNotFound when there is none.
func (db *DB) LatestDeployAttempt(ctx context.Context, serviceName string) (*DeployAttempt, error) {
	got, err := db.ListDeployAttemptsPage(ctx, serviceName, nil, 1)
	if err != nil {
		return nil, err
	}
	if len(got) == 0 {
		return nil, ErrDeployAttemptNotFound
	}
	return &got[0], nil
}

// ListDeployAttemptsPage returns up to limit attempts strictly older than
// after (nil starts at the newest), newest first, without snapshots. It rides
// idx_deploy_attempts_service_started_id.
func (db *DB) ListDeployAttemptsPage(ctx context.Context, serviceName string, after *DeployAttemptKey, limit int) ([]DeployAttempt, error) {
	if limit < 1 {
		limit = 1
	}
	q := `SELECT ` + deployAttemptLightColumns + ` FROM deploy_attempts WHERE service_name = ?`
	args := []any{serviceName}
	if after != nil {
		q += ` AND (started_at < ? OR (started_at = ? AND id < ?))`
		args = append(args, after.StartedAt, after.StartedAt, after.ID)
	}
	q += ` ORDER BY started_at DESC, id DESC LIMIT ?`
	args = append(args, limit)
	return db.queryLightAttempts(ctx, "page deploy attempts for "+serviceName, q, args...)
}

// ListRolledBackDeployAttempts returns, for every service with an automatic rollback in its
// history, its newest per attempts, newest first and without snapshots, in one statement.
func (db *DB) ListRolledBackDeployAttempts(ctx context.Context, per int) (map[string][]DeployAttempt, error) {
	rows, err := db.queryLightAttempts(ctx, "list rolled back deploy attempts",
		`SELECT `+deployAttemptColumns+` FROM (SELECT `+deployAttemptLightColumns+`,
			ROW_NUMBER() OVER (PARTITION BY service_name ORDER BY started_at DESC, id DESC) AS rn
			FROM deploy_attempts WHERE service_name IN (SELECT service_name FROM deploy_attempts WHERE source = ?))
		WHERE rn <= ? ORDER BY service_name, rn`,
		DeployAttemptSourceAutoRollback, max(per, 1))
	if err != nil {
		return nil, err
	}
	out := map[string][]DeployAttempt{}
	for _, a := range rows {
		out[a.ServiceName] = append(out[a.ServiceName], a)
	}
	return out, nil
}

// NewestSucceededDeployAttemptID returns the id of the newest succeeded
// attempt, or "" when none has succeeded.
func (db *DB) NewestSucceededDeployAttemptID(ctx context.Context, serviceName string) (string, error) {
	var id string
	err := db.reader().QueryRowContext(ctx, `SELECT id FROM deploy_attempts WHERE service_name = ? AND status = ? ORDER BY started_at DESC, id DESC LIMIT 1`,
		serviceName, DeployAttemptStatusSucceeded).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: newest succeeded attempt for %q: %w", serviceName, err)
	}
	return id, nil
}

// ListWaitingDeployAttempts returns the queued and running attempts, the only
// ones a queue position or a wait reason is computed from.
func (db *DB) ListWaitingDeployAttempts(ctx context.Context, serviceName string) ([]DeployAttempt, error) {
	return db.queryLightAttempts(ctx, "list waiting deploy attempts for "+serviceName,
		`SELECT `+deployAttemptLightColumns+` FROM deploy_attempts WHERE service_name = ? AND status IN (?, ?) ORDER BY started_at DESC, id DESC`,
		serviceName, DeployAttemptStatusQueued, DeployAttemptStatusRunning)
}

// DeployAttemptRerunOf returns the attempt id id was a rerun of, "" for a
// root or an unknown id.
func (db *DB) DeployAttemptRerunOf(ctx context.Context, id string) (string, error) {
	var parent sql.NullString
	err := db.reader().QueryRowContext(ctx, `SELECT rerun_of FROM deploy_attempts WHERE id = ?`, id).Scan(&parent)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: rerun parent of %q: %w", id, err)
	}
	return parent.String, nil
}

// SucceededDeployImagesBefore returns every image a succeeded attempt older
// than before deployed; idx_deploy_attempts_service_status_started covers it, so no row is read.
func (db *DB) SucceededDeployImagesBefore(ctx context.Context, serviceName string, before DeployAttemptKey) (map[string]bool, error) {
	rows, err := db.reader().QueryContext(ctx, `SELECT DISTINCT image FROM deploy_attempts WHERE service_name = ? AND status = ? AND (started_at < ? OR (started_at = ? AND id < ?))`,
		serviceName, DeployAttemptStatusSucceeded, before.StartedAt, before.StartedAt, before.ID)
	if err != nil {
		return nil, fmt.Errorf("store: images before %s for %q: %w", before.StartedAt, serviceName, err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]bool{}
	for rows.Next() {
		var img string
		if err := rows.Scan(&img); err != nil {
			return nil, fmt.Errorf("store: scan image: %w", err)
		}
		out[img] = true
	}
	return out, rows.Err()
}

// KeyOf is the keyset position of a.
func KeyOf(a DeployAttempt) DeployAttemptKey {
	return DeployAttemptKey{StartedAt: a.StartedAt.UTC().Format(time.RFC3339Nano), ID: a.ID}
}
