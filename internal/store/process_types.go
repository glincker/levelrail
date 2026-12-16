package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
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

// ReleaseKey identifies the content a release run belongs to: the image, plus
// the local image ID when a build produced one, so a rebuilt tag is a new release.
func (s DesiredService) ReleaseKey() string {
	// ref: 6ab17cbbb5a3
	if id := s.LocalImageID(); id != "" {
		return s.Image + "\x00id:" + id
	}
	return s.Image
}

// SaveServiceProcesses replaces a service's process definitions; an empty map
// removes them. Deploys write them through DesiredService.ProcessUpdate instead.
func (db *DB) SaveServiceProcesses(ctx context.Context, service, newImage string, p map[string]spec.Process) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("save service processes: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := saveProcessesTx(ctx, tx, service, newImage, p); err != nil {
		return err
	}
	return tx.Commit()
}

// saveProcessesTx must run before the new desired row is written, so the row it
// reads is still the live release.
func saveProcessesTx(ctx context.Context, tx *sql.Tx, service, newKey string, p map[string]spec.Process) error {
	if len(p) == 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM service_processes WHERE service_name = ?`, service); err != nil {
			return fmt.Errorf("delete service processes: %w", err)
		}
		return nil
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return fmt.Errorf("encode service processes: %w", err)
	}
	if _, ok := p[spec.ProcessRelease]; ok {
		if err := markLiveReleaseSkipped(ctx, tx, service, newKey); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO service_processes (service_name, config, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(service_name) DO UPDATE SET config = excluded.config, updated_at = excluded.updated_at`,
		service, string(raw), time.Now().Unix()); err != nil {
		return fmt.Errorf("save service processes: %w", err)
	}
	return nil
}

// recordAttemptProcesses copies the service's stored definitions into an
// attempt's snapshot. Without overwrite an earlier capture wins.
func recordAttemptProcesses(ctx context.Context, exec func(context.Context, string, ...any) (sql.Result, error), id string, overwrite bool) error {
	if _, err := exec(ctx, `UPDATE deploy_attempts SET config_snapshot = json_set(COALESCE(NULLIF(config_snapshot, ''), '{}'),
		'$.processes_recorded', json('true'),
		'$.processes', json(COALESCE((SELECT config FROM service_processes WHERE service_name = deploy_attempts.service_name), '{}')))
		WHERE id = ? AND (? OR COALESCE(json_extract(NULLIF(config_snapshot, ''), '$.processes_recorded'), 0) = 0)`, id, overwrite); err != nil {
		return fmt.Errorf("record attempt processes: %w", err)
	}
	return nil
}

// applySaveProcesses is the process side of a desired save, in its transaction.
func applySaveProcesses(ctx context.Context, tx *sql.Tx, svc DesiredService) error {
	if svc.ProcessUpdate != nil {
		if err := saveProcessesTx(ctx, tx, svc.Name, svc.ReleaseKey(), *svc.ProcessUpdate); err != nil {
			return err
		}
	}
	if svc.SkipRelease {
		if err := markReleaseSkipped(ctx, tx.ExecContext, svc.Name, svc.ReleaseKey()); err != nil {
			return err
		}
	}
	if svc.ProcessAttemptID == "" {
		return nil
	}
	return recordAttemptProcesses(ctx, tx.ExecContext, svc.ProcessAttemptID, true)
}

// markLiveReleaseSkipped covers a release command being newly declared: the
// image already live never runs it.
func markLiveReleaseSkipped(ctx context.Context, tx *sql.Tx, service, newKey string) error {
	var old string
	err := tx.QueryRowContext(ctx, `SELECT config FROM service_processes WHERE service_name = ?`, service).Scan(&old)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("read service processes: %w", err)
	}
	if old != "" {
		var had map[string]spec.Process
		if err := json.Unmarshal([]byte(old), &had); err != nil {
			return fmt.Errorf("decode service processes: %w", err)
		}
		if _, ok := had[spec.ProcessRelease]; ok {
			return nil
		}
	}
	var cur DesiredService
	err = tx.QueryRowContext(ctx, `SELECT image, COALESCE(image_id, ''), COALESCE(image_id_ref, '') FROM desired_services WHERE name = ?`, service).
		Scan(&cur.Image, &cur.ImageID, &cur.ImageIDRef)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read current image: %w", err)
	}
	if cur.Image == "" || cur.ReleaseKey() == newKey || spec.IsPendingImage(cur.Image) {
		return nil
	}
	return markReleaseSkipped(ctx, tx.ExecContext, service, cur.ReleaseKey())
}

func markReleaseSkipped(ctx context.Context, exec func(context.Context, string, ...any) (sql.Result, error), service, key string) error {
	if _, err := exec(ctx, `INSERT OR IGNORE INTO service_release_runs (service_name, image, status, started_at) VALUES (?, ?, ?, ?)`,
		service, key, ReleaseSkipped, time.Now().Unix()); err != nil {
		return fmt.Errorf("mark release skipped: %w", err)
	}
	return nil
}

// MarkReleaseSkipped records that key needs no release run.
func (db *DB) MarkReleaseSkipped(ctx context.Context, service, key string) error {
	return markReleaseSkipped(ctx, db.ExecContext, service, key)
}

// ImagePreviouslyServed reports whether a rollout of this image (and local
// image ID, when known) was ever observed serving.
func (db *DB) ImagePreviouslyServed(ctx context.Context, service, image, localID string) (bool, error) {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM deploy_attempts WHERE service_name = ? AND image = ? AND status = ?
		AND rollout_state IN (?, ?) AND (? = '' OR running_image_id = ?)`,
		service, image, DeployAttemptStatusSucceeded, RolloutStateServing, RolloutStateSuperseded, localID, localID).Scan(&n); err != nil {
		return false, fmt.Errorf("check served image: %w", err)
	}
	return n > 0, nil
}

// SwapServiceProcesses writes next only while the stored definitions still equal
// old; false means another writer got there first.
func (db *DB) SwapServiceProcesses(ctx context.Context, service string, old, next map[string]spec.Process) (bool, error) {
	was, err := json.Marshal(old)
	if err != nil {
		return false, fmt.Errorf("encode service processes: %w", err)
	}
	now, err := json.Marshal(next)
	if err != nil {
		return false, fmt.Errorf("encode service processes: %w", err)
	}
	res, err := db.ExecContext(ctx, `UPDATE service_processes SET config = ?, updated_at = ? WHERE service_name = ? AND config = ?`,
		string(now), time.Now().Unix(), service, string(was))
	if err != nil {
		return false, fmt.Errorf("swap service processes: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("swap service processes: %w", err)
	}
	return n == 1, nil
}

// IsPreviewService reports whether service belongs to a preview environment.
func (db *DB) IsPreviewService(ctx context.Context, service string) (bool, error) {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM preview_environments WHERE preview_app_id = ?
		OR preview_app_id = (SELECT app_id FROM desired_services WHERE name = ?)`, service, service).Scan(&n); err != nil {
		return false, fmt.Errorf("check preview service: %w", err)
	}
	return n > 0, nil
}

// ProcessResources is the resources one worker runs with: the service's own,
// overridden by what the process sets.
func ProcessResources(base *ServiceResources, p spec.Process) (*ServiceResources, error) {
	if p.Resources == nil {
		return base, nil
	}
	res := ServiceResources{}
	if base != nil {
		res = *base
	}
	if p.Resources.Memory != "" {
		n, err := spec.ParseByteSize(strings.TrimSuffix(p.Resources.Memory, "i"), 1<<50)
		if err != nil {
			return nil, fmt.Errorf("memory: %w", err)
		}
		res.MemoryBytes = n
	}
	if p.Resources.CPU > 0 {
		res.NanoCPUs = int64(p.Resources.CPU * 1e9)
	}
	return &res, nil
}

// WorkerReservation totals the memory and CPU all worker replicas hold.
func WorkerReservation(base *ServiceResources, procs map[string]spec.Process) (memory, nanoCPUs int64, err error) {
	for _, name := range spec.WorkerNames(procs) {
		p := procs[name]
		n := int64(1)
		if p.Replicas != nil {
			n = int64(*p.Replicas)
		}
		res, err := ProcessResources(base, p)
		if err != nil {
			return 0, 0, fmt.Errorf("process %s: %w", name, err)
		}
		if res == nil {
			continue
		}
		mem := res.MemoryBytes
		if mem == 0 {
			mem = res.ShmSizeBytes
		}
		memory += mem * n
		nanoCPUs += res.NanoCPUs * n
	}
	return memory, nanoCPUs, nil
}

// quotaWorkerUsage sums worker reservations of the services in a quota scope.
func quotaWorkerUsage(ctx context.Context, q quotaQuerier, join, where, scopeID string) (memory, nanoCPUs int64, err error) {
	rows, err := q.QueryContext(ctx, `SELECT COALESCE(s.resources, ''), sp.config FROM service_processes sp
		JOIN desired_services s ON s.name = sp.service_name `+join+` WHERE `+where, scopeID)
	if err != nil {
		return 0, 0, fmt.Errorf("worker usage: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var rawRes, rawProcs string
		if err := rows.Scan(&rawRes, &rawProcs); err != nil {
			return 0, 0, fmt.Errorf("scan worker usage: %w", err)
		}
		var base *ServiceResources
		if rawRes != "" {
			if err := json.Unmarshal([]byte(rawRes), &base); err != nil {
				return 0, 0, fmt.Errorf("decode resources: %w", err)
			}
		}
		var procs map[string]spec.Process
		if err := json.Unmarshal([]byte(rawProcs), &procs); err != nil {
			return 0, 0, fmt.Errorf("decode service processes: %w", err)
		}
		m, c, err := WorkerReservation(base, procs)
		if err != nil {
			return 0, 0, err
		}
		memory, nanoCPUs = memory+m, nanoCPUs+c
	}
	return memory, nanoCPUs, rows.Err()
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
