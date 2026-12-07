package ingress

import (
	"context"
	"log/slog"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
)

// SleepSource lists apps with a sleep-when-idle setting.
type SleepSource interface {
	ListAppSleep(ctx context.Context) ([]store.AppSleep, error)
}

// WithAppWake serves a waking-up page for sleeping apps. dial is the control
// plane listener the page's wake request is proxied to, token its shared secret.
func WithAppWake(src SleepSource, dial, token string) Option {
	return func(c *Controller) { c.sleepSource, c.wakeDial, c.wakeToken = src, dial, token }
}

// SleepGate lets a sleep wait for its wake route: BeginPass lists the apps
// still running but falling asleep, and applied reports this pass is live.
type SleepGate interface {
	BeginPass() (falling map[string]bool, applied func())
	StackSleep(ctx context.Context) bool
	Waking(name string) (seq uint64, ok bool)
	Woken(name string, seq uint64)
}

// WithSleepGate publishes wake routes before a sleeping app's containers stop.
func WithSleepGate(g SleepGate) Option { return func(c *Controller) { c.sleepGate = g } }

// beginSleepPass must run before services are listed, or a stop in between is missed.
func (c *Controller) beginSleepPass() (map[string]bool, func()) {
	if c.sleepGate == nil {
		return nil, func() {}
	}
	return c.sleepGate.BeginPass()
}

// waking is read live, not per pass: a wake can land after services were listed.
func (c *Controller) waking(name string) (uint64, bool) {
	if c.sleepGate == nil || c.wakeDial == "" {
		return 0, false
	}
	return c.sleepGate.Waking(name)
}

// wokenAfterApply forgets the wakes whose backend this pass published.
func (c *Controller) wokenAfterApply(routed map[string]uint64) {
	for name, seq := range routed {
		c.sleepGate.Woken(name, seq)
	}
}

// sleepingStacks names the apps asleep as one stack, so members with no sleep
// setting of their own still answer with a wake route.
func (c *Controller) sleepingStacks(ctx context.Context, services []store.DesiredService, sleeping, falling map[string]bool) map[string]bool {
	out := map[string]bool{}
	if c.sleepGate == nil || len(sleeping) == 0 || !c.sleepGate.StackSleep(ctx) {
		return out
	}
	for _, s := range services {
		if s.AppID != "" && sleeping[s.Name] && (s.Suspended || falling[s.Name]) {
			out[s.AppID] = true
		}
	}
	return out
}

// sleepingApps returns the names of apps asleep right now.
func (c *Controller) sleepingApps(ctx context.Context) map[string]bool {
	if c.sleepSource == nil || c.wakeDial == "" {
		return nil
	}
	rows, err := c.sleepSource.ListAppSleep(ctx)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: list sleeping apps failed, treating none as asleep", slog.String("error", err.Error()))
		return nil
	}
	out := make(map[string]bool, len(rows))
	for _, r := range rows {
		if r.Sleeping {
			out[r.ServiceName] = true
		}
	}
	return out
}

func (c *Controller) wakeRoute(name string, hosts []string) ingress.WakeRoute {
	return ingress.WakeRoute{Hosts: hosts, Dial: c.wakeDial, Token: c.wakeToken, App: name}
}
