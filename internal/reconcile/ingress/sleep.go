package ingress

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/reconcile/application"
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
	WakeWindow() time.Duration
	Waking(name string) (seq uint64, at time.Time, ok bool)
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
func (c *Controller) waking(name string) (uint64, time.Time, bool) {
	if c.sleepGate == nil || c.wakeDial == "" {
		return 0, time.Time{}, false
	}
	return c.sleepGate.Waking(name)
}

// wokenAfterApply forgets the wakes whose backend this pass published.
func (c *Controller) wokenAfterApply(routed map[string]uint64) {
	for name, seq := range routed {
		c.sleepGate.Woken(name, seq)
	}
}

// sleepView is what the sleep table says about each app this pass.
type sleepView struct {
	// asleep are apps marked sleeping; stacked are the members their recorded stack sleep stopped.
	asleep, stacked map[string]bool
	// recent were woken within the wake window, so a backendless one still answers with its wake route.
	recent map[string]bool
	// enabled are apps with their own sleep setting.
	enabled map[string]bool
}

// sleepingApps reads the sleep table once. Stack members come from what each
// sleep recorded, so turning stack sleep off never strands a sleeping stack.
func (c *Controller) sleepingApps(ctx context.Context, now time.Time, services []store.DesiredService) sleepView {
	v := sleepView{asleep: map[string]bool{}, stacked: map[string]bool{}, recent: map[string]bool{}, enabled: map[string]bool{}}
	if c.sleepSource == nil || c.wakeDial == "" {
		return v
	}
	rows, err := c.sleepSource.ListAppSleep(ctx)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: list sleeping apps failed, treating none as asleep", slog.String("error", err.Error()))
		return v
	}
	var window time.Duration
	if c.sleepGate != nil {
		window = c.sleepGate.WakeWindow()
	}
	appOf := make(map[string]string, len(services))
	for _, svc := range services {
		appOf[svc.Name] = svc.AppID
	}
	for _, r := range rows {
		v.enabled[r.ServiceName] = true
		switch {
		case r.Sleeping:
			v.asleep[r.ServiceName] = true
			for _, m := range r.StackMembers {
				v.stacked[m] = true
			}
			// Asleep since before members were recorded: the whole stack may be stopped.
			if app := appOf[r.ServiceName]; r.StackUnrecorded && app != "" {
				for _, svc := range services {
					if svc.AppID == app {
						v.stacked[svc.Name] = true
					}
				}
			}
		case !r.Since.IsZero() && now.Sub(r.Since) < window:
			v.recent[r.ServiceName] = true
			for _, m := range r.StackMembers {
				v.recent[m] = true
			}
		}
	}
	return v
}

// freshAfterWake reports whether dial is a backend that came up after the wake
// at, not the old container still being stopped with its Ready from before sleep.
func (c *Controller) freshAfterWake(ctx context.Context, svc store.DesiredService, dial string, at, readyAt time.Time) bool {
	if readyAt.After(at) {
		return true
	}
	if !c.isLocalNode(svc.NodeID) {
		return false
	}
	state, err := c.inspectLocal(ctx, application.ContainerName(svc.Name, application.NameImage(svc), svc.RestartNonce))
	if err != nil || state == nil || !state.Created.After(at) {
		return false
	}
	d, ok := dialAddr(state, svc.Port)
	return ok && d == dial
}

func (c *Controller) wakeRoute(name string, hosts []string) ingress.WakeRoute {
	return ingress.WakeRoute{Hosts: hosts, Dial: c.wakeDial, Token: c.wakeToken, App: name}
}
