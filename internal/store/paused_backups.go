package store

import (
	"context"
	"fmt"
)

// ListPausedServiceVolumes returns every configured volume schedule that is paused.
func (db *DB) ListPausedServiceVolumes(ctx context.Context) ([]ServiceVolumeBackupConfig, error) {
	// ref: d69f58cbbbf3
	rows, err := db.QueryContext(ctx, `
		SELECT service_name, volume_name
		FROM service_volume_backups
		WHERE backup_schedule != '' AND backup_target_id IS NOT NULL AND backup_paused = 1
		ORDER BY service_name, volume_name
	`)
	if err != nil {
		return nil, fmt.Errorf("store: list paused service volumes: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	var out []ServiceVolumeBackupConfig
	for rows.Next() {
		c := ServiceVolumeBackupConfig{BackupPaused: true}
		if err := rows.Scan(&c.ServiceName, &c.VolumeName); err != nil {
			return nil, fmt.Errorf("store: scan paused service volume row: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate paused service volume rows: %w", err)
	}
	return out, nil
}

// ListPausedComposeServices returns every enabled compose dump schedule that is paused.
func (db *DB) ListPausedComposeServices(ctx context.Context) ([]ComposeServiceBackup, error) {
	return db.queryComposeServiceBackups(ctx, `WHERE backup_schedule != '' AND backup_target_id IS NOT NULL AND enabled = 1 AND backup_paused = 1`)
}
