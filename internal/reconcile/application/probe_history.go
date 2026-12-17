package application

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/probe"
)

// Probe kinds and outcomes recorded in the per-app history.
const (
	ProbeKindLiveness = "liveness"
	ProbeKindStartup  = "startup"

	ProbePass    = "pass"
	ProbeFail    = "fail"
	ProbeTimeout = "timeout"

	defaultProbeHistory         = 50
	defaultProbePersistInterval = 5 * time.Minute
)

// ProbeSample is one probe result. It carries the failure kind only, never probe output.
type ProbeSample struct {
	At        time.Time `json:"at"`
	Kind      string    `json:"kind"`
	Target    string    `json:"target"`
	Outcome   string    `json:"outcome"`
	Reason    string    `json:"reason,omitempty"`
	LatencyMS int64     `json:"latency_ms"`
	// RestartSkipped marks a failure that was due a restart while self-heal was off.
	RestartSkipped bool `json:"restart_skipped,omitempty"`
}

// ProbeStore keeps probe results across control plane restarts.
type ProbeStore interface {
	SaveProbeResult(ctx context.Context, p store.ProbeResult, keep int) error
	ListProbeResults(ctx context.Context, perApp int) ([]store.ProbeResult, error)
	DeleteProbeResults(ctx context.Context, app string) error
}

// probeWriteTimeout bounds a history write so a busy database cannot stall a reconcile pass.
const probeWriteTimeout = 2 * time.Second

func dropProbeResults(ps ProbeStore, app string) {
	ctx, cancel := context.WithTimeout(context.Background(), probeWriteTimeout)
	defer cancel()
	if err := ps.DeleteProbeResults(ctx, app); err != nil {
		slog.Warn("reconcile: drop probe history failed", slog.String("service", app), slog.String("error", err.Error()))
	}
}

func (t *LivenessTracker) skipped(name string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.skipNoted[name]
}

// noteSkip is true the first time name's restart is skipped since it last recovered or restarted.
func (t *LivenessTracker) noteSkip(name string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.skipNoted[name] {
		return false
	}
	if t.skipNoted == nil {
		t.skipNoted = map[string]bool{}
	}
	t.skipNoted[name] = true
	return true
}

func (t *LivenessTracker) clearSkipNote(name string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.skipNoted, name)
}

type probeKey struct{ app, target, kind string }

// SetProbeStore loads the stored history and persists later results. Set it before the tracker is shared.
func (t *LivenessTracker) SetProbeStore(ctx context.Context, ps ProbeStore, perApp int) error {
	stored, err := ps.ListProbeResults(ctx, perApp)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.probeStore = ps
	if err != nil {
		return fmt.Errorf("load probe history: %w", err)
	}
	t.history, t.saved = map[string][]ProbeSample{}, map[probeKey]ProbeSample{}
	for _, p := range stored {
		s := ProbeSample{At: p.At, Kind: p.Kind, Target: p.Target, Outcome: p.Outcome, Reason: p.Reason, LatencyMS: p.LatencyMS, RestartSkipped: p.RestartSkipped}
		t.history[p.App] = append(t.history[p.App], s)
		t.saved[probeKey{p.App, p.Target, p.Kind}] = s
	}
	return nil
}

// persistDue reports whether s is worth a write: a changed result, or a periodic sample.
// Writing every probe would mean a database write per replica every few seconds.
func (t *LivenessTracker) persistDue(app string, s ProbeSample, every time.Duration) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.probeStore == nil {
		return false
	}
	k := probeKey{app, s.Target, s.Kind}
	last, ok := t.saved[k]
	if ok && last.Outcome == s.Outcome && last.Reason == s.Reason && s.At.Sub(last.At) < every {
		return false
	}
	if t.saved == nil {
		t.saved = map[probeKey]ProbeSample{}
	}
	t.saved[k] = s
	return true
}

// markRestartSkipped flags target's newest result. ok is true when that changes what is stored.
func (t *LivenessTracker) markRestartSkipped(app, target, kind string) (ProbeSample, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	all := t.history[app]
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].Target != target || all[i].Kind != kind {
			continue
		}
		all[i].RestartSkipped = true
		k := probeKey{app, target, kind}
		if t.probeStore == nil || t.saved[k].RestartSkipped {
			return ProbeSample{}, false
		}
		t.saved[k] = all[i]
		return all[i], true
	}
	return ProbeSample{}, false
}

func (t *LivenessTracker) persist(ctx context.Context, app string, s ProbeSample, keep int) {
	t.mu.Lock()
	ps := t.probeStore
	t.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, probeWriteTimeout)
	defer cancel()
	err := ps.SaveProbeResult(ctx, store.ProbeResult{App: app, At: s.At, Kind: s.Kind, Target: s.Target, Outcome: s.Outcome,
		Reason: s.Reason, LatencyMS: s.LatencyMS, RestartSkipped: s.RestartSkipped}, keep)
	if err != nil {
		slog.Warn("reconcile: save probe result failed", slog.String("service", app), slog.String("error", err.Error()))
	}
}

// noteProbeRestartSkipped records that a failed probe would have restarted target.
func (c *Controller) noteProbeRestartSkipped(ctx context.Context, target, kind, reason, would string) {
	if c.liveness.noteSkip(target) {
		c.addHealEvent(ctx, "Self-heal skipped: turned off for this app", reason+": would "+would)
	}
	if s, ok := c.liveness.markRestartSkipped(c.serviceName, target, kind); ok {
		c.liveness.persist(ctx, c.serviceName, s, c.health().ProbeHistory)
	}
}

// RecordProbe appends one result for app, keeping only the newest limit.
func (t *LivenessTracker) RecordProbe(app string, s ProbeSample, limit int) {
	// ref: a88f76ea75a9
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.history == nil {
		t.history = map[string][]ProbeSample{}
	}
	all := append(t.history[app], s)
	if over := len(all) - limit; over > 0 {
		all = slices.Delete(all, 0, over)
	}
	t.history[app] = all
}

// ProbeHistory returns up to limit of app's newest results, oldest first.
func (t *LivenessTracker) ProbeHistory(app string, limit int) []ProbeSample {
	t.mu.Lock()
	defer t.mu.Unlock()
	all := t.history[app]
	if over := len(all) - limit; over > 0 {
		all = all[over:]
	}
	return append([]ProbeSample{}, all...)
}

// checkAndRecord runs one probe and adds its result to the app's history.
func (c *Controller) checkAndRecord(ctx context.Context, kind, target string, at probe.Target, cfg store.ServiceProbe) error {
	start := time.Now()
	err := c.prober().Check(ctx, at, cfg.ProbeConfig())
	s := ProbeSample{At: start.UTC(), Kind: kind, Target: target, Outcome: ProbePass, LatencyMS: time.Since(start).Milliseconds()}
	if err != nil {
		s.Outcome = ProbeFail
		var failure *probe.Failure
		if errors.As(err, &failure) {
			s.Reason = string(failure.Kind)
		}
		if errors.Is(err, context.DeadlineExceeded) || (failure != nil && failure.Kind == probe.FailureTimeout) {
			s.Outcome = ProbeTimeout
		}
	}
	if s.Reason != string(probe.FailureUnsupported) {
		d := c.health()
		c.liveness.RecordProbe(c.serviceName, s, d.ProbeHistory)
		if c.liveness.persistDue(c.serviceName, s, d.ProbePersistInterval) {
			c.liveness.persist(ctx, c.serviceName, s, d.ProbeHistory)
		}
	}
	return err
}
