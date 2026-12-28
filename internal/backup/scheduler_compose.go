package backup

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/cronexpr"
)

// ComposeServiceScheduleStore is the optional store surface for compose database service schedules.
type ComposeServiceScheduleStore interface {
	ListScheduledComposeServices(ctx context.Context) ([]store.ComposeServiceBackup, error)
	PruneComposeServiceBackupRuns(ctx context.Context, app, service string, keep int, olderThan time.Time) ([]store.PrunedBackup, error)
}

// ScheduledComposeServiceRunner is *ComposeServiceRunner's RunComposeServiceBackup.
type ScheduledComposeServiceRunner interface {
	RunComposeServiceBackup(ctx context.Context, runID, app, service, engine, targetID string) error
}

// ComposeAppChecker is the optional surface the scheduler uses to skip schedules of deleted apps.
type ComposeAppChecker interface {
	ComposeAppExists(ctx context.Context, app string) (bool, error)
}

func composeScheduleKey(app, service string) string { return app + "/" + service }

// tickComposeServices fires due compose database service schedules. Called with s.mu held.
func (s *Scheduler) tickComposeServices(ctx context.Context) error {
	cs, ok := s.Store.(ComposeServiceScheduleStore)
	if !ok || s.ComposeServices == nil {
		return nil
	}
	rows, err := cs.ListScheduledComposeServices(ctx)
	if err != nil {
		return fmt.Errorf("backup: scheduler: list scheduled compose services: %w", err)
	}
	if s.composeNextRun == nil {
		s.composeNextRun = make(map[string]time.Time)
	}

	seen := make(map[string]struct{}, len(rows))
	var errs []error
	for _, c := range rows {
		key := composeScheduleKey(c.App, c.Service)
		seen[key] = struct{}{}
		now := s.now()
		if s.composeAppGone(ctx, c.App, key) {
			continue
		}
		sched, perr := cronexpr.Parse(c.BackupSchedule)
		if perr != nil {
			s.log().Warn("backup: scheduler: invalid compose service schedule, skipping",
				slog.String("service_ref", key), slog.String("error", perr.Error()))
			continue
		}
		loc, zerr := cronexpr.LoadZone(c.BackupTimezone)
		if zerr != nil {
			s.log().Warn("backup: scheduler: invalid time zone, skipping",
				slog.String("service_ref", key), slog.String("error", zerr.Error()))
			continue
		}
		s.forgetMoved(s.composeNextRun, scheduleCompose, key, zonedExpr(c.BackupSchedule, c.BackupTimezone))
		next, known := s.composeNextRun[key]
		if !known || next.IsZero() {
			s.armIn(s.composeNextRun, key, key, sched, loc, now, !known)
			s.catchUpCompose(ctx, key, c, sched, now)
			continue
		}
		if !cronexpr.Due(next, now) || !s.windowOpen(ctx, now) {
			continue
		}
		s.armIn(s.composeNextRun, key, key, sched, loc, now, true)
		// Leave it due, so it runs once the restore ends. Asked before the stopped check.
		release, free := TryClaimBackup(ComposeBusyName(c.App, c.Service))
		if !free {
			s.composeNextRun[key] = next
			continue
		}
		if s.composeServiceStopped(ctx, c) {
			release()
			s.log().Info("backup: scheduled run skipped", slog.String("service_ref", key), slog.String("reason", SkipReasonServiceStopped))
			continue
		}
		rerr := s.runScheduledCompose(ctx, cs, c)
		release()
		if rerr != nil {
			errs = append(errs, fmt.Errorf("compose service %q: %w", key, rerr))
		}
	}
	s.markCaughtUp(scheduleCompose)
	for key := range s.composeNextRun {
		if _, ok := seen[key]; !ok {
			delete(s.composeNextRun, key)
		}
	}
	for key := range s.composeOrphanLogged {
		if _, ok := seen[key]; !ok {
			delete(s.composeOrphanLogged, key)
		}
	}
	return errors.Join(errs...)
}

func (s *Scheduler) catchUpCompose(ctx context.Context, key string, c store.ComposeServiceBackup, sched *cronexpr.Schedule, now time.Time) {
	h, ok := s.Store.(interface {
		LastComposeServiceBackupStart(ctx context.Context, app, service string) (time.Time, bool, error)
	})
	if !ok {
		return
	}
	var status lastStatus
	if st, ok := s.Store.(interface {
		LastComposeServiceBackupStatus(ctx context.Context, app, service string) (string, error)
	}); ok {
		status = func(ctx context.Context) (string, error) {
			return st.LastComposeServiceBackupStatus(ctx, c.App, c.Service)
		}
	}
	// The tick already skipped a zone that does not load.
	loc, _ := cronexpr.LoadZone(c.BackupTimezone)
	s.catchUpIn(ctx, scheduleCompose, s.composeNextRun, key, c.BackupSchedule, sched, loc, now, func(ctx context.Context) (time.Time, bool, error) {
		return h.LastComposeServiceBackupStart(ctx, c.App, c.Service)
	}, status)
}

// composeServiceStopped reads the member's desired state. A read error lets the run go ahead, so a store
// problem shows up as a failed run and never as a silent skip.
func (s *Scheduler) composeServiceStopped(ctx context.Context, c store.ComposeServiceBackup) bool {
	r, ok := s.Store.(interface {
		GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error)
	})
	if !ok {
		return false
	}
	svc, err := r.GetDesiredService(ctx, c.App+"-"+c.Service)
	return err == nil && svc != nil && svc.Suspended
}

// composeAppGone is a safety net for schedule rows left behind by a deleted app. It logs once per schedule.
func (s *Scheduler) composeAppGone(ctx context.Context, app, key string) bool {
	ck, ok := s.Store.(ComposeAppChecker)
	if !ok {
		return false
	}
	exists, err := ck.ComposeAppExists(ctx, app)
	if err != nil || exists {
		return false
	}
	if s.composeOrphanLogged == nil {
		s.composeOrphanLogged = make(map[string]struct{})
	}
	if _, done := s.composeOrphanLogged[key]; !done {
		s.composeOrphanLogged[key] = struct{}{}
		s.log().Warn("backup: scheduler: compose service schedule belongs to a deleted app, skipping",
			slog.String("service_ref", key))
	}
	delete(s.composeNextRun, key)
	return true
}

func (s *Scheduler) runScheduledCompose(ctx context.Context, cs ComposeServiceScheduleStore, c store.ComposeServiceBackup) error {
	label := composeScheduleKey(c.App, c.Service)
	runID, err := RandomComposeRunID()
	if err != nil {
		return err
	}
	if runErr := s.ComposeServices.RunComposeServiceBackup(ctx, runID, c.App, c.Service, c.Engine, c.BackupTargetID); runErr != nil {
		s.log().Error("backup: scheduled compose service run failed",
			slog.String("service_ref", label), slog.String("id", runID), slog.String("error", runErr.Error()))
		return runErr
	}
	keep, olderThan, ok := s.ruleFor(ctx, c.BackupTargetID, c.BackupRetain, c.BackupRetainDays)
	if !ok {
		return nil
	}
	pruned, pruneErr := cs.PruneComposeServiceBackupRuns(ctx, c.App, c.Service, keep, olderThan)
	if pruneErr != nil {
		s.log().Error("backup: scheduled compose retention prune failed",
			slog.String("service_ref", label), slog.String("error", pruneErr.Error()))
		return nil
	}
	if len(pruned) > 0 {
		s.deletePrunedObjects(ctx, label, pruned)
	}
	return nil
}
