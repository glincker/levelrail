package store

import (
	"context"
	"fmt"
)

// ScheduledVolumeRef names one service volume that has a backup schedule and target.
type ScheduledVolumeRef struct {
	ServiceName, VolumeName string
}

// ListProtectedServiceVolumes returns every volume with a schedule and target, paused ones included.
func (db *DB) ListProtectedServiceVolumes(ctx context.Context) ([]ScheduledVolumeRef, error) {
	// ref: 9cbe1998c073
	rows, err := db.QueryContext(ctx, `
		SELECT service_name, volume_name FROM service_volume_backups
		WHERE backup_schedule != '' AND backup_target_id IS NOT NULL AND backup_target_id != ''`)
	if err != nil {
		return nil, fmt.Errorf("store: list protected service volumes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ScheduledVolumeRef
	for rows.Next() {
		var v ScheduledVolumeRef
		if err := rows.Scan(&v.ServiceName, &v.VolumeName); err != nil {
			return nil, fmt.Errorf("store: scan protected service volume: %w", err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate protected service volumes: %w", err)
	}
	return out, nil
}
