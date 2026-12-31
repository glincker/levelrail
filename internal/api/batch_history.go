package api

import (
	"context"

	"github.com/glincker/levelrail/internal/store"
)

type recentBackupBatcher interface {
	RecentBackupHistoryForDatabases(ctx context.Context, names []string, limit int) (map[string][]store.BackupHistory, error)
}

// recentBackupsByDatabase batches the lookup when the store can, else one query per database.
func (rt *Router) recentBackupsByDatabase(ctx context.Context, names []string, limit int) (map[string][]store.BackupHistory, error) {
	if b, ok := rt.backupHistory.(recentBackupBatcher); ok {
		return b.RecentBackupHistoryForDatabases(ctx, names, limit)
	}
	out := make(map[string][]store.BackupHistory, len(names))
	for _, n := range names {
		history, err := rt.backupHistory.ListBackupHistory(ctx, n, limit, nil)
		if err != nil {
			return nil, err
		}
		out[n] = history
	}
	return out, nil
}

type latestSQLRunBatcher interface {
	LatestDatabaseSQLRuns(ctx context.Context, scheduleIDs []string) (map[string][]store.DatabaseSQLRun, error)
}

// latestSQLRuns batches the newest run of each schedule when the store can.
func latestSQLRuns(ctx context.Context, st SQLScheduleStore, ids []string) (map[string][]store.DatabaseSQLRun, error) {
	if b, ok := st.(latestSQLRunBatcher); ok {
		return b.LatestDatabaseSQLRuns(ctx, ids)
	}
	out := make(map[string][]store.DatabaseSQLRun, len(ids))
	for _, id := range ids {
		runs, err := st.ListDatabaseSQLRuns(ctx, id, 1)
		if err != nil {
			return nil, err
		}
		out[id] = runs
	}
	return out, nil
}
