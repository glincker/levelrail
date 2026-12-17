package application

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/deploysafety"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/startupgate"
	"github.com/glincker/levelrail/internal/store"
)

// Applied when the spec leaves a liveness field unset. The interval
// matches the reconcile engine's own resync cadence, since a
// level-triggered probe can never run more often than the loop it runs
// in; the threshold matches Kubernetes' own default.
const (
	defaultLivenessInterval = 30 * time.Second
	defaultLivenessFailures = 3
	// A startup probe is polled faster than liveness and gets a long budget,
	// since its whole job is to tolerate a slow start.
	defaultStartupInterval = 5 * time.Second
	defaultStartupFailures = 30
)

// livenessSeverity orders one pass's outcomes so a multi-replica service
// reports the worst thing that happened rather than the last.
type livenessSeverity int

const (
	livenessOK livenessSeverity = iota
	livenessProbeUnavailable
	livenessDegraded
	livenessRepairDisabled
	livenessStartupFailed
	livenessRestarted
	livenessRestartFailed
)

// livenessOutcome is one replica's liveness result, or the worst of a
// whole pass's. err carries the detail the reported condition's Message
// shows, and is nil only when severity is livenessOK.
type livenessOutcome struct {
	severity livenessSeverity
	err      error
}

// livenessEntry is one container's probe history.
type livenessEntry struct {
	failures  int
	lastProbe time.Time
}

// LivenessTracker counts consecutive liveness failures per container,
// in memory only and never persisted. Persisting it would make the
// check depend on state carried across an interruption, which this
// codebase's reconcilers are not allowed to do (every pass re-derives
// what to do from observed state). The documented tradeoff: restarting
// the control plane resets every counter, so an already-failing app can
// take up to one extra threshold's worth of probes before it is
// restarted.
//
// Keyed by container name, which already carries the service name, so
// one tracker is safely shared by every service's controller. It has to
// be: the controller set is rebuilt from desired state on every
// reconcile pass (cmd/levelrail's dynamicSource), so a controller's own
// state never survives the pass that created it. See WithLivenessTracker.
type LivenessTracker struct {
	mu    sync.Mutex
	state map[string]*livenessEntry
	// flagged holds containers reported unhealthy, kept across reset so a restart does not hide the failure.
	flagged map[string]string // container -> service
	observe func(container, service string, unhealthy bool, failures int, at time.Time)
	// history holds the newest probe results per app; probeStore and saved make it survive a restart.
	history    map[string][]ProbeSample
	probeStore ProbeStore
	saved      map[probeKey]ProbeSample
	// skipNoted and startupFlagged live here because controller state does not survive a pass.
	skipNoted      map[string]bool
	startupFlagged map[string]bool
	// startup holds liveness off per container until its startup probe passes.
	startup *startupgate.Gate
}

// SetObserver reports a container going unhealthy (failures reached the threshold) and recovering
// (a probe passed, or the container is gone). Set it before the tracker is shared.
func (t *LivenessTracker) SetObserver(fn func(container, service string, unhealthy bool, failures int, at time.Time)) {
	t.mu.Lock()
	t.observe = fn
	t.mu.Unlock()
}

func (t *LivenessTracker) flag(name, service string, unhealthy bool, failures int, now time.Time) {
	t.mu.Lock()
	fn := t.observe
	prev, was := t.flagged[name]
	if unhealthy {
		t.flagged[name] = service
	} else {
		delete(t.flagged, name)
		service = prev
	}
	t.mu.Unlock()
	if fn != nil && (unhealthy || was) {
		fn(name, service, unhealthy, failures, now)
	}
}

// NewLivenessTracker builds an empty tracker. Long-running callers want
// exactly one, shared across every controller they build.
func NewLivenessTracker() *LivenessTracker {
	return &LivenessTracker{state: make(map[string]*livenessEntry), flagged: make(map[string]string), startup: startupgate.New()}
}

// due reports whether name is ready for its next probe. This is the
// only rate limit on probing: Reconcile runs on every Docker event, far
// more often than any sane probe interval.
func (t *LivenessTracker) due(name string, now time.Time, interval time.Duration) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	entry, ok := t.state[name]
	if !ok {
		return true
	}
	return now.Sub(entry.lastProbe) >= interval
}

func (t *LivenessTracker) recordSuccess(name string, now time.Time) {
	t.mu.Lock()
	entry := t.entry(name)
	entry.failures = 0
	entry.lastProbe = now
	_, was := t.flagged[name]
	t.mu.Unlock()
	if was {
		t.flag(name, "", false, 0, now)
	}
}

// recordFailure counts one failed probe and returns the resulting
// consecutive-failure count.
func (t *LivenessTracker) recordFailure(name string, now time.Time) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	entry := t.entry(name)
	entry.failures++
	entry.lastProbe = now
	return entry.failures
}

// reset clears name's failure history and restarts its probe interval,
// so a container that just (re)started is never judged by the failures
// of the instance it replaced.
func (t *LivenessTracker) reset(name string, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.state[name] = &livenessEntry{lastProbe: now}
	t.startup.Reset(name)
	delete(t.skipNoted, name)
}

// resetAll is reset for every name in names, plus retain: the shape a
// pass that actually deployed something needs.
func (t *LivenessTracker) resetAll(serviceName string, names []string, now time.Time) {
	t.retain(serviceName, names)
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, name := range names {
		t.state[name] = &livenessEntry{lastProbe: now}
		t.startup.Reset(name)
		delete(t.skipNoted, name)
	}
}

// retain drops serviceName's history for every container not in names,
// so an image change (which renames every target) cannot leave dead
// counters behind. Scoped to serviceName's own containers because one
// tracker is shared by every service's controller.
func (t *LivenessTracker) retain(serviceName string, names []string) {
	t.mu.Lock()
	keep := make(map[string]bool, len(names))
	for _, name := range names {
		keep[name] = true
	}
	var gone []string
	for name := range t.state {
		if !keep[name] && ownsContainer(serviceName, name) {
			delete(t.state, name)
			t.startup.Reset(name)
		}
	}
	for name := range t.flagged {
		if !keep[name] && ownsContainer(serviceName, name) {
			gone = append(gone, name)
		}
	}
	// No containers left means the app is gone or stopped: a later app with the same name starts clean.
	var dropStored ProbeStore
	if len(names) == 0 && t.history[serviceName] != nil {
		delete(t.history, serviceName)
		dropStored = t.probeStore
	}
	gonePrefix := func(name string) bool { return !keep[name] && ownsContainer(serviceName, name) }
	for k := range t.saved {
		if k.app == serviceName && gonePrefix(k.target) {
			delete(t.saved, k)
		}
	}
	for name := range t.skipNoted {
		if gonePrefix(name) {
			delete(t.skipNoted, name)
		}
	}
	for name := range t.startupFlagged {
		if gonePrefix(name) {
			delete(t.startupFlagged, name)
		}
	}
	t.mu.Unlock()
	if dropStored != nil {
		dropProbeResults(dropStored, serviceName)
	}
	for _, name := range gone {
		t.flag(name, serviceName, false, 0, time.Now())
	}
}

// entry returns name's history, creating it if needed. Callers hold mu.
func (t *LivenessTracker) entry(name string) *livenessEntry {
	if existing, ok := t.state[name]; ok {
		return existing
	}
	entry := &livenessEntry{}
	t.state[name] = entry
	return entry
}

// checkLiveness probes every target due for a probe and restarts any
// container whose consecutive failures reach the spec'd threshold. It
// is what makes a hung-but-running container visible: readiness only
// ever runs during a deploy's cutover, so without this a container that
// deadlocks after passing readiness is never checked again.
//
// Fully opt-in, exactly like readiness: a service with no
// health.liveness block, or an HTTP probe but no port, is never probed.
func (c *Controller) checkLiveness(ctx context.Context, targets []string, desired *store.DesiredService) livenessOutcome {
	cfg := livenessProbeFor(desired)
	startup := startupProbeFor(desired)
	if cfg == nil && startup == nil {
		c.liveness.retain(c.serviceName, nil)
		return livenessOutcome{}
	}
	c.liveness.retain(c.serviceName, targets)

	now := time.Now()
	worst := livenessOutcome{}
	defaults := c.health()
	for _, target := range targets {
		if startup != nil {
			held, out := c.checkReplicaStartup(ctx, target, desired, *startup, now)
			if out.severity > worst.severity {
				worst = out
			}
			if held {
				continue
			}
		}
		if cfg == nil {
			continue
		}
		interval := cfg.Interval
		if interval <= 0 {
			interval = defaults.LivenessInterval
		}
		threshold := cfg.Failures
		if threshold <= 0 {
			threshold = defaults.LivenessFailures
		}
		out := c.checkReplicaLiveness(ctx, target, desired, *cfg, interval, threshold, now)
		if out.severity > worst.severity {
			worst = out
		}
	}
	return worst
}

func (c *Controller) checkReplicaLiveness(ctx context.Context, target string, desired *store.DesiredService, cfg store.ServiceProbe, interval time.Duration, threshold int, now time.Time) livenessOutcome {
	if !c.liveness.due(target, now, interval) {
		return livenessOutcome{}
	}

	state, err := c.inspectByName(ctx, target)
	if err != nil {
		return livenessOutcome{severity: livenessProbeUnavailable, err: fmt.Errorf("liveness probe: inspect %q: %w", target, err)}
	}
	if state == nil || !state.Running {
		// ensureReplicaRunning already owns a missing or stopped
		// container; probing one would only bank a meaningless failure
		// against the instance that replaces it.
		c.liveness.reset(target, now)
		return livenessOutcome{}
	}

	at, err := c.probeTarget(ctx, state, cfg, desired.Port, desired.NodeID)
	if err != nil {
		return livenessOutcome{severity: livenessProbeUnavailable, err: fmt.Errorf("liveness probe: %w", err)}
	}

	probeErr := c.checkAndRecord(ctx, ProbeKindLiveness, target, at, cfg)
	if probeErr == nil {
		c.liveness.recordSuccess(target, now)
		c.liveness.clearSkipNote(target)
		return livenessOutcome{}
	}
	return c.handleLivenessFailure(ctx, target, desired, state, threshold, now, probeErr)
}

// handleLivenessFailure counts one failure and, once threshold
// consecutive failures are in, restarts the container.
func (c *Controller) handleLivenessFailure(ctx context.Context, target string, desired *store.DesiredService, state *docker.ContainerState, threshold int, now time.Time, probeErr error) livenessOutcome {
	failures := c.liveness.recordFailure(target, now)
	if failures >= threshold {
		c.liveness.flag(target, c.serviceName, true, failures, now)
	}
	if failures < threshold {
		return livenessOutcome{severity: livenessDegraded, err: fmt.Errorf("liveness probe for %q failed (%d/%d): %w", target, failures, threshold, probeErr)}
	}

	if c.selfHealOff(desired) {
		c.noteProbeRestartSkipped(ctx, target, ProbeKindLiveness, healLivenessFailed, "restart the unresponsive container")
		return livenessOutcome{severity: livenessRepairDisabled, err: fmt.Errorf("liveness probe for %q failed %d times; self-heal is off so the container was not restarted", target, failures)}
	}
	if held, out := c.restartHeld(target, now); held {
		return out
	}
	if err := c.restartReplica(ctx, state); err != nil {
		return livenessOutcome{severity: livenessRestartFailed, err: fmt.Errorf("liveness probe for %q failed %d times and the restart failed: %w", target, failures, err)}
	}
	// A flapping probe must reach the same quarantine a crash loop does.
	c.restartBackoff.recordRestart(target, now)
	c.liveness.reset(target, now)
	c.recordSelfHeal(ctx, healLivenessFailed, "restarted "+target+" after "+strconv.Itoa(failures)+" failed liveness probes")
	return livenessOutcome{severity: livenessRestarted, err: fmt.Errorf("liveness probe for %q failed %d times (%v), container restarted", target, failures, probeErr)} //nolint:errorlint // probeErr can be nil when the probe reports no error
}

// restartHeld reports whether the crash-loop breaker or its backoff delay
// forbids a probe-driven restart right now, with the outcome to report.
func (c *Controller) restartHeld(target string, now time.Time) (bool, livenessOutcome) {
	if held, restarts := c.restartBackoff.Quarantined(target); held {
		return true, livenessOutcome{severity: livenessRepairDisabled, err: errors.New(deploysafety.QuarantineMessage(target, restarts))}
	}
	if wait, restarts := c.restartBackoff.remaining(target, now); wait > 0 {
		return true, livenessOutcome{severity: livenessDegraded, err: errors.New(deploysafety.CrashLoopMessage(target, restarts, wait))}
	}
	return false, livenessOutcome{}
}

// restartReplica stops and starts the container in place, so its name
// (and with it every ContainerName-based lookup, ingress included) is
// unchanged. A failure leaves it stopped, which the next pass's
// ensureReplicaRunning already knows how to recover: start it, or
// recreate it if Start keeps failing.
func (c *Controller) restartReplica(ctx context.Context, state *docker.ContainerState) error {
	if err := c.stopContainer(ctx, state.ID); err != nil {
		return fmt.Errorf("stop %q: %w", state.Name, err)
	}
	if err := c.startContainer(ctx, state.ID); err != nil {
		return fmt.Errorf("start %q: %w", state.Name, err)
	}
	return nil
}

// steadyStateResult is the tail every strategy takes on a pass that
// deployed nothing: the replica set is already converged, so the
// liveness check is the only thing left to run.
func (c *Controller) steadyStateResult(ctx context.Context, targets []string, desired *store.DesiredService) (reconcile.Result, error) {
	out := c.checkLiveness(ctx, targets, desired)
	switch out.severity {
	case livenessRestarted:
		return notReady("LivenessFailedRestarting", out.err), fmt.Errorf("application/%s: %w", c.serviceName, out.err)
	case livenessRestartFailed:
		return notReady("LivenessRestartFailed", out.err), fmt.Errorf("application/%s: %w", c.serviceName, out.err)
	case livenessDegraded:
		// Still serving and still under the threshold, which is the
		// whole point of having a threshold: one blip must not flip the
		// app to "attention needed" in the dashboard.
		return readyWithDetail("LivenessDegraded", out.err), nil
	case livenessStartupFailed:
		return notReady("StartupFailedSelfHealOff", out.err), nil
	case livenessRepairDisabled:
		return readyWithDetail(reasonDriftRepairDisabled, out.err), nil
	case livenessProbeUnavailable:
		// No evidence the app is unhealthy, only that this pass could
		// not find out, so the error surfaces without downgrading
		// Status, the same shape RunningStaleCleanupFailed already has.
		return readyWithDetail("LivenessProbeUnavailable", out.err), fmt.Errorf("application/%s: %w", c.serviceName, out.err)
	default:
		return ready("AlreadyRunning"), nil
	}
}
