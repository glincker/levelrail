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
// "latest" means the newest fork in the archive, which may be one a rolled back attempt left behind.
// ownID is the attempt being planned.
func recoveryTimeline(history []store.PITRRestoreHistory, ownID string, backup store.BaseBackupHistory, target time.Time) (string, error) {
	// ref: 4964e5f6be3a
	var between, after, kept, undone time.Time
	var taken time.Time
	for _, h := range history {
		if h.ID == ownID || strings.HasPrefix(h.Error, cloneNotePrefix) {
			continue
		}
		if h.Status == store.BackupStatusRunning || h.ForkState == store.PITRForkOpen || h.ForkState == store.PITRForkStopping {
			return "", fmt.Errorf("point-in-time restore %s of %q is not settled yet, so it is not known which data is current. Wait for it to finish, or restart Levelrail if it was cut off", h.ID, backup.DatabaseName)
		}
		if h.ForkState == store.PITRForkUndone {
			at, err := time.Parse(time.RFC3339, h.ForkedAt)
			if err != nil {
				return "", fmt.Errorf("read when point-in-time restore %s was rolled back: %w", h.ID, err)
			}
			undone = laterOf(undone, at)
			continue
		}
		if h.Status != store.BackupStatusSucceeded && h.ForkState != store.PITRForkKept {
			continue
		}
		if taken.IsZero() {
			var err error
			if taken, err = backupTakenAt(backup); err != nil {
				return "", err
			}
		}
		settledAt := h.ForkedAt
		if settledAt == "" {
			settledAt = h.FinishedAt
		}
		done, err := time.Parse(time.RFC3339, settledAt)
		if err != nil {
			continue
		}
		kept = laterOf(kept, done)
		if !done.After(taken) {
			continue
		}
		// The database was stopped meanwhile, so neither branch has a write at that time to stop at.
		if began, err := time.Parse(time.RFC3339, h.StartedAt); err == nil && !target.Before(began) && target.Before(done) {
			return "", fmt.Errorf("nothing can be restored to %s: point-in-time restore %s was replacing the data at that time. Pick a time before %s or after %s",
				target.UTC().Format(time.RFC3339), h.ID, began.UTC().Format(time.RFC3339), done.UTC().Format(time.RFC3339))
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
		between = laterOf(between, done)
	}
	// A rolled back fork stays the newest one until another restore promotes.
	deadEnd := !undone.IsZero() && !kept.After(undone)
	switch {
	case after.IsZero() && !deadEnd:
		return timelineLatest, nil
	case between.IsZero():
		return timelineCurrent, nil
	case after.IsZero():
		return "", fmt.Errorf("base backup %q cannot reach %s: a point-in-time restore finished after the backup, and a later one was rolled back. Pick a base backup taken after %s",
			backup.ID, target.UTC().Format(time.RFC3339), between.UTC().Format(time.RFC3339))
	}
	return "", fmt.Errorf("base backup %q cannot reach %s: a point-in-time restore finished between them and another one after that time. Pick a base backup taken after %s",
		backup.ID, target.UTC().Format(time.RFC3339), between.UTC().Format(time.RFC3339))
}

func laterOf(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// backupTakenAt is when the backup's data was read, or when it settled for rows without a start.
func backupTakenAt(backup store.BaseBackupHistory) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, backup.StartedAt); err == nil {
		return t, nil
	}
	return baseBackupSettledAt(backup)
}
