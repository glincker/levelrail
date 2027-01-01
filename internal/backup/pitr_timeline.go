package backup

import (
	"fmt"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const (
	// timelineLatest follows every branch made since the base backup.
	timelineLatest = "latest"
	// timelineCurrent stays on the base backup's own timeline.
	timelineCurrent = "current"
	// cloneDone marks a succeeded restore into a new database, which leaves the source's timeline alone.
	cloneDone = "done"
)

// recoveryTimeline picks the WAL branch holding the data as it was at target. An
// in-place restore forks the log, so "latest" would silently skip what was
// written before a later restore. A row without the clone mark counts as in place.
func recoveryTimeline(history []store.PITRRestoreHistory, backup store.BaseBackupHistory, target time.Time) (string, error) {
	// ref: 4964e5f6be3a
	var between, after time.Time
	var taken time.Time
	for _, h := range history {
		if h.Status != store.BackupStatusSucceeded || strings.HasPrefix(h.Error, cloneNotePrefix) {
			continue
		}
		if taken.IsZero() {
			var err error
			if taken, err = backupTakenAt(backup); err != nil {
				return "", err
			}
		}
		done, err := time.Parse(time.RFC3339, h.FinishedAt)
		if err != nil || !done.After(taken) {
			continue
		}
		fork, forkErr := time.Parse(time.RFC3339, h.TargetTimestamp)
		if done.After(target) {
			// A later restore that forked at or past target keeps target on its branch.
			if forkErr != nil || fork.Before(target) {
				after = done
			}
			continue
		}
		// A restore that forked before this backup's data left the backup off the new branch.
		if forkErr == nil && fork.Before(taken) {
			return "", fmt.Errorf("base backup %q is on a branch that point-in-time restore %s abandoned. Pick a base backup taken after %s",
				backup.ID, h.ID, done.UTC().Format(time.RFC3339))
		}
		if done.After(between) {
			between = done
		}
	}
	switch {
	case after.IsZero():
		return timelineLatest, nil
	case between.IsZero():
		return timelineCurrent, nil
	}
	return "", fmt.Errorf("base backup %q cannot reach %s: a point-in-time restore finished between them and another one after that time. Pick a base backup taken after %s",
		backup.ID, target.UTC().Format(time.RFC3339), between.UTC().Format(time.RFC3339))
}

// backupTakenAt is when the backup's data was read, or when it settled for rows without a start.
func backupTakenAt(backup store.BaseBackupHistory) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, backup.StartedAt); err == nil {
		return t, nil
	}
	return baseBackupSettledAt(backup)
}
