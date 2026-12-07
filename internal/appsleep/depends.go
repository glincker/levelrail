package appsleep

import (
	"context"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/backup"
)

// wakeDependencies starts the sleeping services name depends on, deepest first,
// so an awake service never calls a sleeping one.
func wakeDependencies(ctx context.Context, sleep interface {
	// ref: 2059878523de
	SetAppSleeping(ctx context.Context, serviceName string, sleeping bool, now time.Time) error
}, apps Apps, name string, now time.Time) error {
	members := stackMembers(ctx, apps, name)
	need := map[string]bool{name: true}
	// members lists dependencies first, so walking backwards follows every chain.
	for i := len(members) - 1; i >= 0; i-- {
		if !need[members[i]] {
			continue
		}
		svc, err := apps.GetDesiredService(ctx, members[i])
		if err != nil {
			continue
		}
		for _, d := range append(append([]string{}, svc.DependsOn...), svc.DependsOnHealthy...) {
			need[svc.AppID+"-"+d] = true
		}
	}
	for _, m := range members {
		row, ok := hasSleepRow(ctx, sleep, m)
		if m == name || !need[m] || !ok || !row.Sleeping || backup.CheckNoImport(m) != nil {
			continue
		}
		if c, ok := sleep.(interface {
			SpendCapped(ctx context.Context, name string) (bool, error)
		}); ok {
			if capped, err := c.SpendCapped(ctx, m); err != nil || capped {
				continue
			}
		}
		if err := sleep.SetAppSleeping(ctx, m, false, now); err != nil {
			return fmt.Errorf("wake dependency %q: %w", m, err)
		}
		if err := apps.UpdateServiceSuspended(ctx, m, false); err != nil {
			_ = sleep.SetAppSleeping(ctx, m, true, row.Since)
			return fmt.Errorf("wake dependency %q: %w", m, err)
		}
		recordCompanionWake(ctx, sleep, m, row.Since, now)
	}
	return nil
}
