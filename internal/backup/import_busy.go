package backup

import (
	"errors"
	"sync"
)

// ErrImportInProgress means a volume import is running for the app.
var ErrImportInProgress = errors.New("backup: a volume import is running for this app, retry when it finishes")

// ErrBackupInProgress means a backup of the database is running, so its data must not be replaced.
var ErrBackupInProgress = errors.New("backup: a backup of this database is running, retry when it finishes")

var (
	importMu   sync.Mutex
	importApps = map[string]int{}
	// backupRuns counts running backups per database, under importMu so a backup and a restore cannot both start.
	backupRuns = map[string]int{}
)

// MarkImport records an import under way for app; the returned func clears it.
func MarkImport(app string) func() {
	importMu.Lock()
	importApps[app]++
	importMu.Unlock()
	return func() { clearImport(app) }
}

// TryMarkImport marks app only when nothing else holds it, checking and marking in one step.
func TryMarkImport(app string) (func(), bool) {
	importMu.Lock()
	defer importMu.Unlock()
	if importApps[app] > 0 {
		return nil, false
	}
	importApps[app]++
	return func() { clearImport(app) }, true
}

// TryMarkRestore marks a database busy for a run that replaces its data, refusing while
// another job holds it or a backup reads it.
func TryMarkRestore(database string) (func(), error) {
	key := DatabaseBusyKey(database)
	importMu.Lock()
	defer importMu.Unlock()
	if importApps[key] > 0 {
		return nil, ErrImportInProgress
	}
	if backupRuns[database] > 0 {
		return nil, ErrBackupInProgress
	}
	importApps[key]++
	return func() { clearImport(key) }, nil
}

// TryClaimBackup claims a database for a backup unless a restore, import or similar holds it.
func TryClaimBackup(database string) (release func(), ok bool) {
	importMu.Lock()
	defer importMu.Unlock()
	if importApps[DatabaseBusyKey(database)] > 0 {
		return nil, false
	}
	return addBackupRun(database), true
}

// claimBackup counts a running backup without asking, because a restore takes its safety backup while it holds the database.
func claimBackup(database string) (release func()) {
	importMu.Lock()
	defer importMu.Unlock()
	return addBackupRun(database)
}

// addBackupRun needs importMu held.
func addBackupRun(database string) func() {
	backupRuns[database]++
	return sync.OnceFunc(func() {
		importMu.Lock()
		defer importMu.Unlock()
		if backupRuns[database]--; backupRuns[database] <= 0 {
			delete(backupRuns, database)
		}
	})
}

func clearImport(app string) {
	importMu.Lock()
	defer importMu.Unlock()
	if importApps[app]--; importApps[app] <= 0 {
		delete(importApps, app)
	}
}

// CheckNoImport returns ErrImportInProgress while an import runs for app. Every
// path that starts or un-suspends an app calls it, so no container mounts a
// volume mid-import.
func CheckNoImport(app string) error {
	importMu.Lock()
	defer importMu.Unlock()
	if importApps[app] > 0 {
		return ErrImportInProgress
	}
	return nil
}

// DatabaseBusyKey is the MarkImport key for a managed database, kept apart from
// app names so a database and an app sharing a name never block each other.
func DatabaseBusyKey(name string) string { return "db:" + name }
