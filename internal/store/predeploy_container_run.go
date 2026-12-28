package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Pre-deploy run states. Pending means the command never started or failed cleanly, so it may run in a
// new container. Unknown is a running container whose record was lost.
const (
	PreDeployPending     = "pending"
	PreDeployStarted     = "started"
	PreDeploySucceeded   = "succeeded"
	PreDeploySkipped     = "skipped"
	PreDeployInterrupted = "interrupted"
	PreDeployUnknown     = "unknown"
)

// PreDeployContainerRun is the pre-deploy command run of one container.
type PreDeployContainerRun struct {
	ContainerID string
	ServiceName string
	// ReleaseID is the image identity the controller deploys, as in ReleaseRun.
	ReleaseID   string
	CommandHash string
	Status      string
	StartedAt   time.Time
	// Released names the containers stopped for this one, comma separated.
	Released string
}

// Settled reports whether the container may take over.
func (r PreDeployContainerRun) Settled() bool {
	// ref: b8380abbceba
	return r.Status == PreDeploySucceeded || r.Status == PreDeploySkipped
}

// SavePreDeployContainerRun writes run, replacing the container's earlier state.
func (db *DB) SavePreDeployContainerRun(ctx context.Context, run PreDeployContainerRun) error {
	if _, err := db.ExecContext(ctx, `INSERT OR REPLACE INTO predeploy_container_runs
		(container_id, service_name, release_id, command_hash, status, started_at, released) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		run.ContainerID, run.ServiceName, run.ReleaseID, run.CommandHash, run.Status, run.StartedAt.Unix(), run.Released); err != nil {
		return fmt.Errorf("store: save pre-deploy run of %q: %w", run.ServiceName, err)
	}
	return nil
}

// FinishPreDeployContainerRun sets the outcome of a started run; a missing row is an error.
func (db *DB) FinishPreDeployContainerRun(ctx context.Context, containerID, status string) error {
	res, err := db.ExecContext(ctx, `UPDATE predeploy_container_runs SET status = ? WHERE container_id = ?`, status, containerID)
	if err != nil {
		return fmt.Errorf("store: finish pre-deploy run: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: finish pre-deploy run: %w", err)
	}
	if n == 0 {
		return errors.New("store: finish pre-deploy run: no run recorded for this container")
	}
	return nil
}

// ForgetPreDeployContainerRun drops the row of a removed container. A command that was cut off keeps
// its row, since that blocks the release until a person retries it.
func (db *DB) ForgetPreDeployContainerRun(ctx context.Context, containerID string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM predeploy_container_runs WHERE container_id = ? AND status NOT IN (?, ?)`,
		containerID, PreDeployStarted, PreDeployInterrupted); err != nil {
		return fmt.Errorf("store: delete pre-deploy run: %w", err)
	}
	return nil
}

// GetPreDeployContainerRun returns nil when the container has no run.
func (db *DB) GetPreDeployContainerRun(ctx context.Context, containerID string) (*PreDeployContainerRun, error) {
	r := PreDeployContainerRun{ContainerID: containerID}
	var started int64
	err := db.QueryRowContext(ctx, `SELECT service_name, release_id, command_hash, status, started_at, released
		FROM predeploy_container_runs WHERE container_id = ?`, containerID).
		Scan(&r.ServiceName, &r.ReleaseID, &r.CommandHash, &r.Status, &started, &r.Released)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get pre-deploy run: %w", err)
	}
	r.StartedAt = time.Unix(started, 0).UTC()
	return &r, nil
}

// UnfinishedPreDeployRuns lists the runs of a release that never reported an outcome, newest first.
func (db *DB) UnfinishedPreDeployRuns(ctx context.Context, service, releaseID string) ([]PreDeployContainerRun, error) {
	rows, err := db.QueryContext(ctx, `SELECT container_id, command_hash, status, started_at, released FROM predeploy_container_runs
		WHERE service_name = ? AND release_id = ? AND status IN (?, ?, ?) ORDER BY started_at DESC, rowid DESC`,
		service, releaseID, PreDeployStarted, PreDeployInterrupted, PreDeployUnknown)
	if err != nil {
		return nil, fmt.Errorf("store: list unfinished pre-deploy runs of %q: %w", service, err)
	}
	defer func() { _ = rows.Close() }()
	var out []PreDeployContainerRun
	for rows.Next() {
		r := PreDeployContainerRun{ServiceName: service, ReleaseID: releaseID}
		var started int64
		if err := rows.Scan(&r.ContainerID, &r.CommandHash, &r.Status, &started, &r.Released); err != nil {
			return nil, fmt.Errorf("store: scan pre-deploy run of %q: %w", service, err)
		}
		r.StartedAt = time.Unix(started, 0).UTC()
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list unfinished pre-deploy runs of %q: %w", service, err)
	}
	return out, nil
}

// ReleasedContainerNames lists the containers stopped for a release that may still have to give way to
// them, so no prune may remove these.
func (db *DB) ReleasedContainerNames(ctx context.Context) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT released FROM predeploy_container_runs WHERE released <> ''
		UNION SELECT container_name FROM released_containers`)
	if err != nil {
		return nil, fmt.Errorf("store: list released containers: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var names string
		if err := rows.Scan(&names); err != nil {
			return nil, fmt.Errorf("store: scan released containers: %w", err)
		}
		out = append(out, strings.Split(names, ",")...)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list released containers: %w", err)
	}
	return out, nil
}

// NeedsRetry reports a run that waits for a person.
func (r PreDeployContainerRun) NeedsRetry() bool {
	return r.Status == PreDeployInterrupted || r.Status == PreDeployUnknown
}

// ClearInterruptedPreDeployRuns lets a release run its pre-deploy command again; false means nothing waited for that.
// The rows turn pending rather than vanish, so a container still running is known to be replaceable.
func (db *DB) ClearInterruptedPreDeployRuns(ctx context.Context, service, releaseID string) (bool, error) {
	res, err := db.ExecContext(ctx, `UPDATE predeploy_container_runs SET status = ? WHERE service_name = ? AND release_id = ? AND status IN (?, ?)`,
		PreDeployPending, service, releaseID, PreDeployInterrupted, PreDeployUnknown)
	if err != nil {
		return false, fmt.Errorf("store: clear interrupted pre-deploy runs of %q: %w", service, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: clear interrupted pre-deploy runs of %q: %w", service, err)
	}
	return n > 0, nil
}
