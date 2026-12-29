package store

import (
	"context"
	"fmt"
)

// ListRecentScheduledComposeBackupRuns returns the newest perService runs of every scheduled
// compose service in one query, newest first. Only App, Service, Status and StartedAt are set.
func (db *DB) ListRecentScheduledComposeBackupRuns(ctx context.Context, perService int) ([]ComposeServiceBackupRun, error) {
	// ref: 17583e42ed84
	rows, err := db.QueryContext(ctx, `
		SELECT app, service, status, started_at FROM (
			SELECT r.app, r.service, r.status, r.started_at,
				ROW_NUMBER() OVER (PARTITION BY r.app, r.service ORDER BY r.started_at DESC, r.id DESC) AS n
			FROM compose_service_backup_runs r
			JOIN compose_service_backups s ON s.app = r.app AND s.service = r.service
			WHERE s.backup_schedule != '' AND s.backup_target_id IS NOT NULL AND s.enabled = 1 AND s.backup_paused = 0
			AND r.instance_id = `+composeInstanceSQL("r.app", "r.service")+`
		) WHERE n <= ? ORDER BY app, service, n`, perService)
	if err != nil {
		return nil, fmt.Errorf("store: list recent compose backup runs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ComposeServiceBackupRun
	for rows.Next() {
		var r ComposeServiceBackupRun
		if err := rows.Scan(&r.App, &r.Service, &r.Status, &r.StartedAt); err != nil {
			return nil, fmt.Errorf("store: scan compose backup run: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate compose backup runs: %w", err)
	}
	return out, nil
}
