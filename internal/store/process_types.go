package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/spec"
)

// Release run states. Skipped marks the image that was live before a release
// command existed, so declaring one never runs it against the old release.
const (
	ReleaseRunning   = "running"
	ReleaseSucceeded = "succeeded"
	ReleaseFailed    = "failed"
	ReleaseSkipped   = "skipped"
)

// ReleaseRun is one release command run, at most one per service and image.
type ReleaseRun struct {
	ServiceName string
	Image       string
	Status      string
	// Owner identifies the control plane process running it.
	Owner      string
	Output     string
	StartedAt  time.Time
	FinishedAt time.Time
}

// SaveServiceProcesses replaces a service's process definitions; an empty map
// removes them. Call it before saving the new image as desired state.
func (db *DB) SaveServiceProcesses(ctx context.Context, service, newImage string, p map[string]spec.Process) error {
	if len(p) == 0 {
		if _, err := db.ExecContext(ctx, `DELETE FROM service_processes WHERE service_name = ?`, service); err != nil {
			return fmt.Errorf("delete service processes: %w", err)
		}
		return nil
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return fmt.Errorf("encode service processes: %w", err)
	}
	if _, ok := p[spec.ProcessRelease]; ok {
		current, err := db.GetDesiredService(ctx, service)
		if err != nil && !errors.Is(err, ErrServiceNotFound) {
			return fmt.Errorf("read current image: %w", err)
		}
		if current != nil && current.Image != "" && current.Image != newImage && !spec.IsPendingImage(current.Image) {
			if _, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO service_release_runs (service_name, image, status, started_at) VALUES (?, ?, ?, ?)`,
				service, current.Image, ReleaseSkipped, time.Now().Unix()); err != nil {
				return fmt.Errorf("mark current release: %w", err)
			}
		}
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO service_processes (service_name, config, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(service_name) DO UPDATE SET config = excluded.config, updated_at = excluded.updated_at`,
		service, string(raw), time.Now().Unix()); err != nil {
		return fmt.Errorf("save service processes: %w", err)
	}
	return nil
}

// GetServiceProcesses returns nil when the service declares none.
func (db *DB) GetServiceProcesses(ctx context.Context, service string) (map[string]spec.Process, error) {
	var raw string
	err := db.QueryRowContext(ctx, `SELECT config FROM service_processes WHERE service_name = ?`, service).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get service processes: %w", err)
	}
	var p map[string]spec.Process
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return nil, fmt.Errorf("decode service processes: %w", err)
	}
	return p, nil
}

// GetReleaseRun returns nil when the image has no release run.
func (db *DB) GetReleaseRun(ctx context.Context, service, image string) (*ReleaseRun, error) {
	r := ReleaseRun{ServiceName: service, Image: image}
	var started, finished int64
	err := db.QueryRowContext(ctx, `SELECT status, owner, output, started_at, finished_at FROM service_release_runs WHERE service_name = ? AND image = ?`,
		service, image).Scan(&r.Status, &r.Owner, &r.Output, &started, &finished)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get release run: %w", err)
	}
	r.StartedAt = time.Unix(started, 0).UTC()
	if finished > 0 {
		r.FinishedAt = time.Unix(finished, 0).UTC()
	}
	return &r, nil
}

// ClaimReleaseRun records a run as running; false means one already exists.
func (db *DB) ClaimReleaseRun(ctx context.Context, service, image, owner string) (bool, error) {
	res, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO service_release_runs (service_name, image, status, owner, started_at) VALUES (?, ?, ?, ?, ?)`,
		service, image, ReleaseRunning, owner, time.Now().Unix())
	if err != nil {
		return false, fmt.Errorf("claim release run: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("claim release run: %w", err)
	}
	return n == 1, nil
}

// FinishReleaseRun stores a run's outcome.
func (db *DB) FinishReleaseRun(ctx context.Context, service, image, status, output string) error {
	if _, err := db.ExecContext(ctx, `UPDATE service_release_runs SET status = ?, output = ?, finished_at = ? WHERE service_name = ? AND image = ?`,
		status, output, time.Now().Unix(), service, image); err != nil {
		return fmt.Errorf("finish release run: %w", err)
	}
	return nil
}

// DeleteFailedReleaseRun clears a failed run so the next pass retries it.
func (db *DB) DeleteFailedReleaseRun(ctx context.Context, service, image string) (bool, error) {
	res, err := db.ExecContext(ctx, `DELETE FROM service_release_runs WHERE service_name = ? AND image = ? AND status = ?`, service, image, ReleaseFailed)
	if err != nil {
		return false, fmt.Errorf("delete failed release run: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("delete failed release run: %w", err)
	}
	return n == 1, nil
}
