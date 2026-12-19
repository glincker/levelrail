package runtimesettings

import (
	"context"
	"time"
)

// KeyLazyLoopWakeInterval is how often an idle background loop checks whether work appeared.
const KeyLazyLoopWakeInterval = "deploys.lazy_loop_wake_interval" //nolint:gosec // setting key, not a credential

// Floor keeps the check from spinning; ceiling keeps a new resource from waiting minutes to be served.
const (
	lazyLoopWakeFloor   = time.Second
	lazyLoopWakeCeiling = 10 * time.Minute
	lazyLoopWakeDefault = 15 * time.Second
)

// ClampLazyLoopWake forces an env seeded value into the validated range, which the seed path does not check.
func ClampLazyLoopWake(d time.Duration) time.Duration {
	// ref: ff9c03b54f52
	return min(max(d, lazyLoopWakeFloor), lazyLoopWakeCeiling)
}

// LazyLoopWake returns the live wake interval, always inside the validated range.
func (s *Service) LazyLoopWake(ctx context.Context) time.Duration {
	if s == nil {
		return lazyLoopWakeDefault
	}
	d := s.Duration(ctx, KeyLazyLoopWakeInterval)
	if d <= 0 {
		return lazyLoopWakeDefault
	}
	return ClampLazyLoopWake(d)
}

func init() {
	Register(Definition{
		Key: KeyLazyLoopWakeInterval, Category: CategoryDeploys, Kind: KindDuration, Default: "15s", Env: "APP_LAZY_LOOP_WAKE_INTERVAL", Apply: ApplyLive,
		CheckValue:  durationRangeCheck(lazyLoopWakeFloor, lazyLoopWakeCeiling),
		Title:       "Idle loop wake interval",
		Description: "How often a background loop that has nothing to do checks whether work appeared, from 1s to 10m. Shorter starts a new resource's loop sooner. The next wait uses a changed value.",
	})
}
