package backup

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// SkipReasonDatabaseStopped is shown where a scheduled backup of a stopped database would have run.
const SkipReasonDatabaseStopped = "database is stopped, backups resume once it is started"

// SkipReasonDatabaseAsleep is the same notice for a sleeping database.
const SkipReasonDatabaseAsleep = "database is asleep, backups resume once it wakes"

// SkipReasonServiceStopped is the notice for a compose database service that is stopped or asleep.
const SkipReasonServiceStopped = "service is stopped, backups resume once it is running"

// SkipReasonVolumeRestore is the notice for a volume that a cut off restore left half filled.
const SkipReasonVolumeRestore = "not backed up: a restore of this volume was cut off and waits for a decision, so its files may be incomplete"

// errVolumeRestoreRuns makes the scheduler try the volume again on its next pass.
var errVolumeRestoreRuns = errors.New("backup: a restore or import of this volume is running")

type volumeNotRunRecorder interface {
	RecordVolumeNotRun(ctx context.Context, historyID, service, volume, targetID, reason string) error
}

// waitForImport holds v's run while its app imports, so it is not recorded as failed and dropped.
func waitForImport(app string) (bool, error) {
	if CheckNoImport(app) != nil {
		return true, errVolumeRestoreRuns
	}
	return false, nil
}

// skipRestoring reports whether a restore of v waits, which is a failed row because somebody has to act. While one
// or an import merely runs the answer is errVolumeRestoreRuns and nothing is recorded.
func (s *Scheduler) skipRestoring(ctx context.Context, v store.ServiceVolumeBackupConfig) (bool, error) {
	st, ok := s.Store.(UnfinishedRestoreLister)
	if !ok {
		return waitForImport(v.ServiceName)
	}
	open, err := st.ListUnfinishedVolumeRestores(ctx)
	if err != nil {
		return true, fmt.Errorf("look for unfinished restores: %w", err)
	}
	i := slices.IndexFunc(open, func(u store.UnfinishedVolumeRestore) bool {
		return u.App == v.ServiceName && u.VolumeName == v.VolumeName
	})
	if i < 0 {
		return waitForImport(v.ServiceName)
	}
	if !open[i].Waiting {
		return true, errVolumeRestoreRuns
	}
	s.log().Warn("backup: scheduled run skipped", slog.String("service_volume", volumeScheduleKey(v.ServiceName, v.VolumeName)), slog.String("reason", SkipReasonVolumeRestore))
	rec, ok := s.Runner.(volumeNotRunRecorder)
	if !ok {
		return true, nil
	}
	historyID, err := randomScheduledBackupHistoryID()
	if err != nil {
		return true, fmt.Errorf("generate history id: %w", err)
	}
	return true, rec.RecordVolumeNotRun(ctx, historyID, v.ServiceName, v.VolumeName, v.BackupTargetID, SkipReasonVolumeRestore)
}

type databaseSleepReader interface {
	GetDatabaseSleep(ctx context.Context, name string) (store.DatabaseSleep, error)
}

func (s *Scheduler) skipReason(ctx context.Context, name string) string {
	r, ok := s.Store.(databaseSleepReader)
	if !ok {
		return SkipReasonDatabaseStopped
	}
	mark, err := r.GetDatabaseSleep(ctx, name)
	if err != nil {
		s.log().Warn("backup: scheduler: read sleep state failed", slog.String("database", name), slog.String("error", err.Error()))
	}
	if mark.Sleeping {
		return SkipReasonDatabaseAsleep
	}
	return SkipReasonDatabaseStopped
}

type backupSkipStore interface {
	SetDatabaseBackupSkip(ctx context.Context, name, reason string, at time.Time) error
}

// skipStopped reports whether d cannot be backed up because it is stopped, keeping the visible skip record current.
// A skip is not a failure: no history row is written, so nothing alerts on it.
func (s *Scheduler) skipStopped(ctx context.Context, d store.DesiredDatabase) bool {
	// ref: 1da799be6295
	reason := ""
	if d.Suspended {
		reason = s.skipReason(ctx, d.Name)
		s.log().Info("backup: scheduled run skipped", slog.String("database", d.Name), slog.String("reason", reason))
	}
	rec, ok := s.Store.(backupSkipStore)
	if !ok || (reason == "" && d.BackupSkipReason == "") {
		return d.Suspended
	}
	if err := rec.SetDatabaseBackupSkip(ctx, d.Name, reason, s.now()); err != nil {
		s.log().Warn("backup: scheduler: record skip failed", slog.String("database", d.Name), slog.String("error", err.Error()))
	}
	return d.Suspended
}
