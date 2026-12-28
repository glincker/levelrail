package scheduledeploy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/cronexpr"
	"github.com/glincker/levelrail/kit/ticker"
)

// RebuildStore holds the per app rebuild schedules.
type RebuildStore interface {
	ListAppRebuildSchedules(ctx context.Context) ([]store.AppRebuildSchedule, error)
	ArmAppRebuildSchedule(ctx context.Context, s store.AppRebuildSchedule, next time.Time) (bool, error)
	RecordAppRebuildResult(ctx context.Context, app string, fired time.Time, result string) error
}

// RebuildTrigger builds an app's latest commit without cache and with fresh base images.
type RebuildTrigger interface {
	TriggerScheduledRebuild(ctx context.Context, app string) (string, error)
}

// Rebuilder fires due rebuild schedules.
type Rebuilder struct {
	Store   RebuildStore
	Freeze  deploy.FreezeStore
	Trigger RebuildTrigger
	Logger  *slog.Logger
	Now     func() time.Time
}

// Run ticks until ctx ends.
func (r *Rebuilder) Run(ctx context.Context, interval time.Duration) error {
	// ref: ada4af59a190
	return ticker.Run(ctx, interval, r.Logger, "scheduledeploy: rebuild", r.Tick)
}

// Tick arms new schedules and fires the due ones.
func (r *Rebuilder) Tick(ctx context.Context) error {
	list, err := r.Store.ListAppRebuildSchedules(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, s := range list {
		if err := r.tickOne(ctx, s); err != nil {
			errs = append(errs, fmt.Errorf("app %q: %w", s.AppName, err))
		}
	}
	return errors.Join(errs...)
}

func (r *Rebuilder) tickOne(ctx context.Context, s store.AppRebuildSchedule) error {
	now := time.Now()
	if r.Now != nil {
		now = r.Now()
	}
	sched, err := cronexpr.Parse(s.Cron)
	if err != nil {
		return fmt.Errorf("parse schedule: %w", err)
	}
	loc, err := time.LoadLocation(s.Timezone)
	if err != nil {
		loc = time.UTC
	}
	if !s.NextFireAt.IsZero() && now.Before(s.NextFireAt) {
		return nil
	}
	due := !s.NextFireAt.IsZero()
	next := cronexpr.NextInLocation(sched, now, loc)
	if !validNext(next, now) {
		return nil
	}
	// Re-armed before firing, so a crash never fires the same run twice.
	armed, err := r.Store.ArmAppRebuildSchedule(ctx, s, next)
	if err != nil || !armed || !due {
		return err
	}
	return r.Store.RecordAppRebuildResult(ctx, s.AppName, now, r.fire(ctx, s.AppName, now))
}

// fire applies the same lock and freeze checks as a scheduled deploy.
func (r *Rebuilder) fire(ctx context.Context, app string, now time.Time) string {
	if r.Freeze != nil {
		if why := deploy.AppLockReason(ctx, r.Freeze, app); why != "" {
			return "skipped: " + why
		}
		status, err := deploy.CheckFreeze(ctx, r.Freeze, app, now)
		if err != nil {
			return "skipped: freeze check failed"
		}
		if status.Frozen {
			return "skipped: deploy freeze active " + status.ActiveText()
		}
	}
	result, err := r.Trigger.TriggerScheduledRebuild(ctx, app)
	if err != nil {
		return "failed: " + err.Error()
	}
	return result
}
