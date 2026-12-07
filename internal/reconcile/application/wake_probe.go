package application

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/probe"
)

// WakeWindowReader tells whether an app was woken from sleep recently.
type WakeWindowReader interface {
	GetAppSleep(ctx context.Context, serviceName string) (store.AppSleep, error)
}

// WithWakeProbe probes a freshly woken app's readiness every interval instead
// of the app's own (slower) interval, so held requests are released on the
// first ready signal. Later checks use the normal interval again.
func WithWakeProbe(r WakeWindowReader, interval time.Duration) Option {
	return func(c *Controller) { c.wakeWindow, c.wakeProbeInterval = r, interval }
}

// wakeProbeConfig shortens cfg.Interval while desired is inside its wake window.
func (c *Controller) wakeProbeConfig(ctx context.Context, desired *store.DesiredService, cfg probe.Config) probe.Config {
	if c.wakeWindow == nil || c.wakeProbeInterval <= 0 {
		return cfg
	}
	a, err := c.wakeWindow.GetAppSleep(ctx, desired.Name)
	if err != nil || a.IdleMinutes <= 0 || a.Sleeping || a.Since.IsZero() {
		return cfg
	}
	if time.Since(a.Since) > c.effectiveReadyBudget(desired) {
		return cfg
	}
	if cfg.Interval <= 0 || cfg.Interval > c.wakeProbeInterval {
		cfg.Interval = c.wakeProbeInterval
	}
	return cfg
}

// wakeFailureRecorder adds one wake_failed row per wake. *store.DB satisfies it.
type wakeFailureRecorder interface {
	RecordWakeFailure(ctx context.Context, serviceName, detail string, since time.Time) (bool, error)
}

// noteWakeFailure puts a failed or crashed wake into the sleep history, since
// the deploy that already succeeded is never rewritten for it.
func (c *Controller) noteWakeFailure(ctx context.Context, desired *store.DesiredService, detail string) {
	r, ok := c.wakeWindow.(wakeFailureRecorder)
	if !ok || !c.recentlyWoken(ctx, desired) {
		return
	}
	a, err := c.wakeWindow.GetAppSleep(ctx, desired.Name)
	if err != nil {
		return
	}
	if _, err := r.RecordWakeFailure(ctx, desired.Name, detail, a.Since); err != nil {
		slog.Warn("reconcile: wake failure history write failed", slog.String("service", desired.Name), slog.String("error", err.Error()))
	}
}

// noteExitAfterWake records a woken container that has exited. One created
// before the wake is a leftover of the sleep, not a crash.
func (c *Controller) noteExitAfterWake(ctx context.Context, state *docker.ContainerState, desired *store.DesiredService) {
	if c.wakeWindow == nil {
		return
	}
	a, err := c.wakeWindow.GetAppSleep(ctx, desired.Name)
	if err != nil || a.Since.IsZero() || state.Created.Before(a.Since) {
		return
	}
	detail := "the container exited after waking"
	if crash := c.exitedCrash(ctx, state.Name); crash != nil {
		detail = crash.Error()
	}
	c.noteWakeFailure(ctx, desired, detail)
}
