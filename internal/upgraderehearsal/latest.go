package upgraderehearsal

import "github.com/glincker/levelrail/internal/store"

// StatusRunning marks a rehearsal that has not finished yet.
const StatusRunning Status = "running"

// LatestBackup returns the newest successful backup of the database, the one a plan would restore.
func LatestBackup(name string, history []store.BackupHistory) (store.BackupHistory, bool) {
	// ref: abf81455f007
	h, _, ok := latestBackup(name, history)
	return h, ok
}
