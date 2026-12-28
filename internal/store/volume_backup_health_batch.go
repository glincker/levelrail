package store

import (
	"context"
	"fmt"
)

// ListVolumeBackupStates maps each volume of serviceName that has a schedule row to the status of its
// newest run ("" when it never ran), with the same filters as ListServiceVolumeBackupHistory.
func (db *DB) ListVolumeBackupStates(ctx context.Context, serviceName string) (map[string]string, error) {
	// ref: 2e3c8757774c
	legacy := legacyBackupsAllowed(ctx)
	hidden := hiddenCopyMarker(ctx)
	rows, err := db.QueryContext(ctx, `
		SELECT s.volume_name, COALESCE((
			SELECT h.status FROM backup_history h
			WHERE h.resource_kind = ? AND h.service_name = s.service_name AND h.volume_name = s.volume_name
			AND (h.instance_id = COALESCE((SELECT instance_id FROM service_instances WHERE name = s.service_name), '-') OR (? AND h.instance_id = ''))
			AND (? = '' OR instr(h.object_key, ?) = 0)
			ORDER BY h.started_at DESC LIMIT 1), '')
		FROM service_volume_backups s WHERE s.service_name = ?`,
		BackupResourceKindVolume, legacy, hidden, hidden, serviceName)
	if err != nil {
		return nil, fmt.Errorf("store: list volume backup states for %q: %w", serviceName, err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var volume, status string
		if err := rows.Scan(&volume, &status); err != nil {
			return nil, fmt.Errorf("store: scan volume backup state: %w", err)
		}
		out[volume] = status
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate volume backup states: %w", err)
	}
	return out, nil
}
