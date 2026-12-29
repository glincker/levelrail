package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// DeployImageSizes is a deploy's image size beside the previous successful one; 0 bytes means unknown.
type DeployImageSizes struct {
	Bytes            int64
	PreviousBytes    int64
	PreviousDeployID string
}

// attemptImageBytesSQL falls back to the build record, then to another deploy of the same image,
// so rows written before the column existed, rollbacks and reruns still resolve.
const attemptImageBytesSQL = `COALESCE(NULLIF(d.image_bytes, 0),
	(SELECT r.image_bytes FROM build_runs r WHERE r.app_name = d.service_name AND r.tag = d.image AND r.image_bytes > 0
		ORDER BY r.started_at DESC LIMIT 1),
	(SELECT o.image_bytes FROM deploy_attempts o WHERE o.service_name = d.service_name AND o.image = d.image AND o.image_bytes > 0
		ORDER BY o.started_at DESC LIMIT 1),
	0)`

// recordAttemptImageBytes keeps the size on the attempt, so pruning build records does not lose it.
func (db *DB) recordAttemptImageBytes(ctx context.Context, id string) error {
	// ref: fb38828abace
	if _, err := db.ExecContext(ctx, `UPDATE deploy_attempts AS d SET image_bytes = `+attemptImageBytesSQL+` WHERE d.id = ?`, id); err != nil {
		return fmt.Errorf("store: record image size of deploy attempt %q: %w", id, err)
	}
	return nil
}

// DeployImageSizes returns the size of attempt id and of the successful deploy of the same app before it.
func (db *DB) DeployImageSizes(ctx context.Context, id string) (DeployImageSizes, error) {
	var out DeployImageSizes
	var app, started string
	err := db.QueryRowContext(ctx, `SELECT d.service_name, d.started_at, `+attemptImageBytesSQL+` FROM deploy_attempts d WHERE d.id = ?`, id).
		Scan(&app, &started, &out.Bytes)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrDeployAttemptNotFound
	}
	if err != nil {
		return out, fmt.Errorf("store: image size of deploy attempt %q: %w", id, err)
	}
	err = db.QueryRowContext(ctx, `SELECT d.id, `+attemptImageBytesSQL+` FROM deploy_attempts d
		WHERE d.service_name = ? AND d.status = ? AND (d.started_at < ? OR (d.started_at = ? AND d.id < ?))
		ORDER BY d.started_at DESC, d.id DESC LIMIT 1`, app, DeployAttemptStatusSucceeded, started, started, id).
		Scan(&out.PreviousDeployID, &out.PreviousBytes)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, fmt.Errorf("store: previous image size of deploy attempt %q: %w", id, err)
	}
	return out, nil
}
