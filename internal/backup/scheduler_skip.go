package backup

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// SkipReasonDatabaseStopped is shown where a scheduled backup of a stopped database would have run.
const SkipReasonDatabaseStopped = "database is stopped, backups resume once it is started"

// SkipReasonDatabaseAsleep is the same notice for a sleeping database.
const SkipReasonDatabaseAsleep = "database is asleep, backups resume once it wakes"

// SkipReasonServiceStopped is the notice for a compose database service that is stopped or asleep.
const SkipReasonServiceStopped = "service is stopped, backups resume once it is running"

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
