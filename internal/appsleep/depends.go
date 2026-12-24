package appsleep

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

// startedDep is a dependency this wake started, kept so a failed wake can put it back.
type startedDep struct {
	name  string
	since time.Time
}

// wakeDependencies starts the sleeping services name depends on, deepest first,
// so an awake service never calls a sleeping one. A dependency that cannot start
// fails the wake; the returned list is what to restore.
func wakeDependencies(ctx context.Context, sleep interface {
	// ref: 2059878523de
	SetAppSleeping(ctx context.Context, serviceName string, sleeping bool, now time.Time) error
}, apps Apps, name string, now time.Time) ([]startedDep, error) {
	members := stackMembers(ctx, apps, name)
	need := map[string]bool{name: true}
	// members lists dependencies first, so walking backwards follows every chain.
	for i := len(members) - 1; i >= 0; i-- {
		if !need[members[i]] {
			continue
		}
		svc, err := apps.GetDesiredService(ctx, members[i])
		if err != nil {
			if members[i] == name {
				continue
			}
			return nil, fmt.Errorf("read dependency %q: %w", members[i], err)
		}
		for _, d := range append(append([]string{}, svc.DependsOn...), svc.DependsOnHealthy...) {
			need[svc.AppID+"-"+d] = true
		}
	}
	reader, ok := sleep.(interface {
		GetAppSleep(ctx context.Context, serviceName string) (store.AppSleep, error)
	})
	if !ok {
		return nil, nil
	}
	var started []startedDep
	for _, m := range members {
		if m == name || !need[m] {
			continue
		}
		row, err := reader.GetAppSleep(ctx, m)
		if err != nil {
			return started, fmt.Errorf("read dependency %q: %w", m, err)
		}
		if row.IdleMinutes <= 0 || !row.Sleeping {
			continue
		}
		if err := mayWake(ctx, sleep, apps, m); err != nil {
			return started, fmt.Errorf("dependency %q cannot wake: %w", m, err)
		}
		markWaking(m)
		if err := sleep.SetAppSleeping(ctx, m, false, now); err != nil {
			return started, fmt.Errorf("wake dependency %q: %w", m, err)
		}
		if err := apps.UpdateServiceSuspended(ctx, m, false); err != nil {
			_ = sleep.SetAppSleeping(ctx, m, true, row.Since)
			return started, fmt.Errorf("wake dependency %q: %w", m, err)
		}
		started = append(started, startedDep{name: m, since: row.Since})
	}
	return started, nil
}

// mayWake reports why a service must stay stopped: an import in progress, saved changes waiting for approval or a spend cap.
func mayWake(ctx context.Context, sleep any, apps Apps, name string) error {
	if err := backup.CheckNoImport(name); err != nil {
		return err
	}
	if err := stoppedStartHeld(ctx, apps, name); err != nil {
		return err
	}
	c, ok := sleep.(interface {
		SpendCapped(ctx context.Context, name string) (bool, error)
	})
	if !ok {
		return nil
	}
	capped, err := c.SpendCapped(ctx, name)
	if err != nil {
		return fmt.Errorf("read spend cap: %w", err)
	}
	if capped {
		return ErrCapped
	}
	return nil
}

// restoreDependencies puts back to sleep what a failed wake started, dependents first.
func restoreDependencies(ctx context.Context, sleep interface {
	SetAppSleeping(ctx context.Context, serviceName string, sleeping bool, now time.Time) error
}, apps Apps, started []startedDep) {
	// The request that asked for the wake may already be gone.
	ctx = context.WithoutCancel(ctx)
	for i := len(started) - 1; i >= 0; i-- {
		d := started[i]
		err := sleep.SetAppSleeping(ctx, d.name, true, d.since)
		if err == nil {
			err = apps.UpdateServiceSuspended(ctx, d.name, true)
		}
		if err != nil {
			slog.Warn("appsleep: restore dependency failed", slog.String("app", d.name), slog.String("error", err.Error()))
		}
	}
}
