package store

import (
	"context"
	"encoding/json"
	"fmt"
)

// RecentBackupHistoryForDatabases returns up to limit newest backups of each
// named database in one query; databases without a backup are absent.
func (db *DB) RecentBackupHistoryForDatabases(ctx context.Context, names []string, limit int) (map[string][]BackupHistory, error) {
	out := make(map[string][]BackupHistory, len(names))
	if len(names) == 0 {
		return out, nil
	}
	raw, err := json.Marshal(names)
	if err != nil {
		return nil, fmt.Errorf("store: encode database names: %w", err)
	}
	rows, err := db.reader().QueryContext(ctx, `
		SELECT `+backupHistoryColumns+` FROM (
			SELECT *, ROW_NUMBER() OVER (PARTITION BY database_name ORDER BY started_at DESC) AS rn
			FROM backup_history WHERE database_name IN (SELECT value FROM json_each(?))
		) WHERE rn <= ? ORDER BY started_at DESC
	`, string(raw), limit)
	if err != nil {
		return nil, fmt.Errorf("store: recent backup history: %w", err)
	}
	defer func() { _ = rows.Close() }()
	history, err := scanBackupHistoryRows(rows)
	if err != nil {
		return nil, fmt.Errorf("store: recent backup history: %w", err)
	}
	for _, h := range history {
		out[h.DatabaseName] = append(out[h.DatabaseName], h)
	}
	return out, nil
}

// LatestDatabaseSQLRuns returns the newest run of each schedule in one query;
// schedules without a run are absent.
func (db *DB) LatestDatabaseSQLRuns(ctx context.Context, scheduleIDs []string) (map[string][]DatabaseSQLRun, error) {
	out := make(map[string][]DatabaseSQLRun, len(scheduleIDs))
	if len(scheduleIDs) == 0 {
		return out, nil
	}
	raw, err := json.Marshal(scheduleIDs)
	if err != nil {
		return nil, fmt.Errorf("store: encode schedule ids: %w", err)
	}
	rows, err := db.QueryContext(ctx, `
		SELECT id, schedule_id, due_at, status, reason, row_count, truncated, sample, duration_ms, started_at, finished_at FROM (
			SELECT *, ROW_NUMBER() OVER (PARTITION BY schedule_id ORDER BY due_at DESC, started_at DESC) AS rn
			FROM database_sql_runs WHERE schedule_id IN (SELECT value FROM json_each(?))
		) WHERE rn = 1
	`, string(raw))
	if err != nil {
		return nil, fmt.Errorf("store: latest sql runs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		r, err := scanSQLRun(rows.Scan)
		if err != nil {
			return nil, err
		}
		out[r.ScheduleID] = []DatabaseSQLRun{r}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: latest sql runs: %w", err)
	}
	return out, nil
}
