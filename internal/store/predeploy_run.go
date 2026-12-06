package store

import (
	"context"
	"fmt"
	"time"
)

// RecordPreDeployRun remembers that a pre-deploy command succeeded for releaseID, an image ID or digest ref.
func (db *DB) RecordPreDeployRun(ctx context.Context, service, releaseID, commandHash string) error {
	// ref: 275e98a67339
	if _, err := db.ExecContext(ctx, `INSERT OR REPLACE INTO service_predeploy_runs (service_name, release_id, command_hash, ran_at)
		VALUES (?, ?, ?, ?)`, service, releaseID, commandHash, time.Now().Unix()); err != nil {
		return fmt.Errorf("store: record pre-deploy run for %q: %w", service, err)
	}
	return nil
}

// HasPreDeployRun reports whether this exact command already succeeded for releaseID.
func (db *DB) HasPreDeployRun(ctx context.Context, service, releaseID, commandHash string) (bool, error) {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM service_predeploy_runs
		WHERE service_name = ? AND release_id = ? AND command_hash = ?`, service, releaseID, commandHash).Scan(&n); err != nil {
		return false, fmt.Errorf("store: check pre-deploy run for %q: %w", service, err)
	}
	return n > 0, nil
}

// ReleaseIDPreviouslyServed reports whether a rollout of this exact image ID or digest pinned ref was
// observed serving. A mutable tag alone never matches.
func (db *DB) ReleaseIDPreviouslyServed(ctx context.Context, service, releaseID string) (bool, error) {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM deploy_attempts WHERE service_name = ? AND status = ?
		AND rollout_state IN (?, ?) AND (running_image_id = ? OR (instr(image, '@sha256:') > 0 AND image = ?))`,
		service, DeployAttemptStatusSucceeded, RolloutStateServing, RolloutStateSuperseded, releaseID, releaseID).Scan(&n); err != nil {
		return false, fmt.Errorf("store: check served release for %q: %w", service, err)
	}
	return n > 0, nil
}

// PreDeployRanSince reports whether any pre-deploy command succeeded for service at or after since.
func (db *DB) PreDeployRanSince(ctx context.Context, service string, since time.Time) (bool, error) {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM service_predeploy_runs WHERE service_name = ? AND ran_at >= ?`,
		service, since.Unix()).Scan(&n); err != nil {
		return false, fmt.Errorf("store: check recent pre-deploy run for %q: %w", service, err)
	}
	return n > 0, nil
}
