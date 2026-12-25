package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// ListDeployBuilds returns the newest limit attempts of a service, newest first,
// with only the fields that say which build served when.
func (db *DB) ListDeployBuilds(ctx context.Context, serviceName string, limit int) ([]DeployAttempt, error) {
	// ref: 6d86fd325fd1
	rows, err := db.reader().QueryContext(ctx, `
		SELECT id, image, commit_sha, source, status, started_at, finished_at, image_digest, rollout_state
		FROM deploy_attempts
		WHERE service_name = ?
		ORDER BY started_at DESC, id DESC
		LIMIT ?`, serviceName, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list deploy builds for %q: %w", serviceName, err)
	}
	defer func() { _ = rows.Close() }()
	var out []DeployAttempt
	for rows.Next() {
		a := DeployAttempt{ServiceName: serviceName}
		var started string
		var finished sql.NullString
		if err := rows.Scan(&a.ID, &a.Image, &a.CommitSHA, &a.Source, &a.Status, &started, &finished,
			&a.ImageDigest, &a.RolloutState); err != nil {
			return nil, fmt.Errorf("store: scan deploy build row: %w", err)
		}
		if a.StartedAt, err = time.Parse(time.RFC3339Nano, started); err != nil {
			return nil, fmt.Errorf("store: parse started_at %q: %w", started, err)
		}
		if finished.Valid {
			t, err := time.Parse(time.RFC3339Nano, finished.String)
			if err != nil {
				return nil, fmt.Errorf("store: parse finished_at %q: %w", finished.String, err)
			}
			a.FinishedAt = &t
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate deploy build rows: %w", err)
	}
	return out, nil
}
