package application

import (
	"context"
	"errors"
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

	defaultProbeHistory = 50
)

// ProbeSample is one probe result. It carries the failure kind only, never probe output.
type ProbeSample struct {
	At        time.Time `json:"at"`
	Kind      string    `json:"kind"`
	Target    string    `json:"target"`
	Outcome   string    `json:"outcome"`
	Reason    string    `json:"reason,omitempty"`
	LatencyMS int64     `json:"latency_ms"`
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
		c.liveness.RecordProbe(c.serviceName, s, c.health().ProbeHistory)
	}
	return err
}
