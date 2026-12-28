package store

import (
	"context"
	"fmt"
)

// BackupSizeSample is what a target held on one day.
type BackupSizeSample struct {
	TargetID string
	Day      string
	Bytes    int64
	Objects  int64
}

// SaveBackupSizeSample records the day's total, replacing an earlier sample of the same day.
func (db *DB) SaveBackupSizeSample(ctx context.Context, s BackupSizeSample) error {
	// ref: 73f664c1f54d
	_, err := db.ExecContext(ctx, `INSERT INTO backup_target_size_samples (target_id, day, bytes, objects) VALUES (?,?,?,?)
		ON CONFLICT(target_id, day) DO UPDATE SET bytes = excluded.bytes, objects = excluded.objects`, s.TargetID, s.Day, s.Bytes, s.Objects)
	if err != nil {
		return fmt.Errorf("store: save backup size sample: %w", err)
	}
	return nil
}

// ListBackupSizeSamples returns a target's samples from sinceDay on, oldest first.
func (db *DB) ListBackupSizeSamples(ctx context.Context, targetID, sinceDay string) ([]BackupSizeSample, error) {
	rows, err := db.QueryContext(ctx, `SELECT target_id, day, bytes, objects FROM backup_target_size_samples
		WHERE target_id = ? AND day >= ? ORDER BY day`, targetID, sinceDay)
	if err != nil {
		return nil, fmt.Errorf("store: list backup size samples: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []BackupSizeSample
	for rows.Next() {
		var s BackupSizeSample
		if err := rows.Scan(&s.TargetID, &s.Day, &s.Bytes, &s.Objects); err != nil {
			return nil, fmt.Errorf("store: scan backup size sample: %w", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list backup size samples: %w", err)
	}
	return out, nil
}
