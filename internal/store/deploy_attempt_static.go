package store

import (
	"context"
	"fmt"
)

// ListDeployAttemptsWindow returns one limit/offset window of a service's attempts, newest
// first and without snapshots, plus the service's total, so a long history is never loaded whole.
func (db *DB) ListDeployAttemptsWindow(ctx context.Context, serviceName string, limit, offset int) ([]DeployAttempt, int, error) {
	// ref: 9a9f5cb09f17
	var total int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM deploy_attempts WHERE service_name = ?`, serviceName).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("store: count deploy attempts for %q: %w", serviceName, err)
	}
	out, err := db.queryLightAttempts(ctx, "window deploy attempts for "+serviceName,
		`SELECT `+deployAttemptLightColumns+` FROM deploy_attempts WHERE service_name = ? ORDER BY started_at DESC, id DESC LIMIT ? OFFSET ?`,
		serviceName, limit, offset)
	return out, total, err
}

// ListStaticRetentionCandidates returns up to limit succeeded static tree attempts with a commit
// and no rollback reason, strictly older than after (nil starts at the newest), newest first.
// These are the only rows static retention can keep; the status index covers the scan.
func (db *DB) ListStaticRetentionCandidates(ctx context.Context, serviceName string, after *DeployAttemptKey, limit int) ([]DeployAttempt, error) {
	if limit < 1 {
		limit = 1
	}
	q := `SELECT ` + deployAttemptLightColumns + ` FROM deploy_attempts
		WHERE service_name = ? AND status = ? AND digest_reason = ? AND commit_sha != '' AND reason NOT LIKE 'RollbackTo:%'`
	args := []any{serviceName, DeployAttemptStatusSucceeded, DigestReasonStaticTree}
	if after != nil {
		q += ` AND (started_at < ? OR (started_at = ? AND id < ?))`
		args = append(args, after.StartedAt, after.StartedAt, after.ID)
	}
	q += ` ORDER BY started_at DESC, id DESC LIMIT ?`
	args = append(args, limit)
	return db.queryLightAttempts(ctx, "static retention candidates for "+serviceName, q, args...)
}
