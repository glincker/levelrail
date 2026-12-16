package application

import (
	"context"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/startupgate"
	"github.com/glincker/levelrail/internal/store"
)

func startupProbeFor(desired *store.DesiredService) *store.ServiceProbe {
	if desired.Health == nil {
		return nil
	}
	return runnableProbe(desired.Health.Startup, desired.Port)
}

// checkReplicaStartup runs the startup probe for one replica until it passes
// once. held is true while liveness must stay off. A replica that exhausts the
// failure budget is restarted and judged again from scratch.
func (c *Controller) checkReplicaStartup(ctx context.Context, target string, desired *store.DesiredService, cfg store.ServiceProbe, now time.Time) (held bool, out livenessOutcome) {
	gate := c.liveness.startup
	if gate.Open(target) {
		return false, livenessOutcome{}
	}
	defaults := c.health()
	interval := cfg.Interval
	if interval <= 0 {
		interval = defaults.StartupInterval
	}
	if !gate.Due(target, now, interval) {
		return true, livenessOutcome{}
	}
	state, err := c.inspectByName(ctx, target)
	if err != nil {
		return true, livenessOutcome{severity: livenessProbeUnavailable, err: fmt.Errorf("startup probe: inspect %q: %w", target, err)}
	}
	if state == nil || !state.Running {
		return true, livenessOutcome{}
	}
	at, err := c.probeTarget(ctx, state, cfg, desired.Port, desired.NodeID)
	if err != nil {
		return true, livenessOutcome{severity: livenessProbeUnavailable, err: fmt.Errorf("startup probe: %w", err)}
	}
	probeErr := c.checkAndRecord(ctx, ProbeKindStartup, target, at, cfg)
	budget := cfg.Failures
	if budget <= 0 {
		budget = defaults.StartupFailures
	}
	switch gate.Observe(target, probeErr == nil, budget, now) {
	case startupgate.Started:
		c.clearRepairDisabled(target + probeNoteSuffix)
		return false, livenessOutcome{}
	case startupgate.Failed:
		if c.selfHealOff(desired) {
			c.noteProbeRestartSkipped(ctx, target, ProbeKindStartup, healStartupFailed, "restart the container that never finished starting")
			return true, livenessOutcome{severity: livenessRepairDisabled, err: fmt.Errorf("startup probe for %q failed %d times; self-heal is off so the container was not restarted", target, budget)}
		}
		if held, out := c.restartHeld(target, now); held {
			return true, out
		}
		if err := c.restartReplica(ctx, state); err != nil {
			return true, livenessOutcome{severity: livenessRestartFailed, err: fmt.Errorf("startup probe for %q failed %d times and the restart failed: %w", target, budget, err)}
		}
		c.restartBackoff.recordRestart(target, now)
		c.liveness.reset(target, now)
		return true, livenessOutcome{severity: livenessRestarted, err: fmt.Errorf("startup probe for %q failed %d times (%v), container restarted", target, budget, probeErr)} //nolint:errorlint // probeErr is the probe's own report
	}
	return true, livenessOutcome{}
}

// startupWindow is how long the startup probe may keep failing: interval times failures.
func startupWindow(cfg store.ServiceProbe, d HealthDefaults) time.Duration {
	interval := cfg.Interval
	if interval <= 0 {
		interval = d.StartupInterval
	}
	failures := cfg.Failures
	if failures <= 0 {
		failures = d.StartupFailures
	}
	return interval * time.Duration(failures)
}
