package store

import (
	"context"
	"fmt"
	"time"
)

// BackupRunPoint is the start and outcome of one database backup run.
type BackupRunPoint struct {
	StartedAt string
	Status    string
}

// BackupDay counts the backup runs of one local calendar day.
type BackupDay struct {
	Date      string `json:"date"`
	Succeeded int    `json:"succeeded"`
	Failed    int    `json:"failed"`
	Running   int    `json:"running"`
}

const backupDayLayout = "2006-01-02"

// ListBackupRunPoints returns the runs of databaseName started at or after since.
func (db *DB) ListBackupRunPoints(ctx context.Context, databaseName string, since time.Time) ([]BackupRunPoint, error) {
	rows, err := db.reader().QueryContext(ctx, `SELECT started_at, status FROM backup_history
		WHERE database_name = ? AND resource_kind = ? AND started_at >= ?`,
		databaseName, BackupResourceKindDatabase, since.UTC().Format(time.RFC3339))
	if err != nil {
		return nil, fmt.Errorf("store: list backup runs for %q: %w", databaseName, err)
	}
	defer func() { _ = rows.Close() }()
	var out []BackupRunPoint
	for rows.Next() {
		var p BackupRunPoint
		if err := rows.Scan(&p.StartedAt, &p.Status); err != nil {
			return nil, fmt.Errorf("store: scan backup run for %q: %w", databaseName, err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate backup runs for %q: %w", databaseName, err)
	}
	return out, nil
}

// BackupDaysStart is local midnight of the first day in a window of days ending today.
func BackupDaysStart(now time.Time, loc *time.Location, days int) time.Time {
	y, m, d := now.In(loc).Date()
	return time.Date(y, m, d-days+1, 0, 0, 0, 0, loc)
}

// BucketBackupDays counts runs per calendar day in loc, oldest day first, empty days included.
func BucketBackupDays(runs []BackupRunPoint, now time.Time, loc *time.Location, days int) []BackupDay {
	y, m, d := now.In(loc).Date()
	out := make([]BackupDay, days)
	index := make(map[string]int, days)
	for i := range out {
		// Noon keeps a clock change from skipping or repeating a date.
		out[i].Date = time.Date(y, m, d-days+1+i, 12, 0, 0, 0, loc).Format(backupDayLayout)
		index[out[i].Date] = i
	}
	for _, r := range runs {
		at, err := time.Parse(time.RFC3339, r.StartedAt)
		if err != nil {
			continue
		}
		i, ok := index[at.In(loc).Format(backupDayLayout)]
		if !ok {
			continue
		}
		switch r.Status {
		case BackupStatusSucceeded:
			out[i].Succeeded++
		case BackupStatusFailed:
			out[i].Failed++
		case BackupStatusRunning:
			out[i].Running++
		}
	}
	return out
}
