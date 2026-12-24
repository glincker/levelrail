package canary

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/canarypolicy"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

// Pair is the ingress upstream addresses (host:port) of an app's stable
// release and its canary, as the ingress controller last routed them.
type Pair struct {
	Stable string
	Canary string
}

// Dials is the shared record of which upstream is which release.
type Dials struct {
	mu sync.RWMutex
	m  map[string]Pair
}

// NewDials returns an empty record.
func NewDials() *Dials { return &Dials{m: make(map[string]Pair)} }

// Set records app's current upstreams.
func (d *Dials) Set(app string, p Pair) {
	d.mu.Lock()
	d.m[app] = p
	d.mu.Unlock()
}

// Delete forgets app, used when its canary is not receiving traffic.
func (d *Dials) Delete(app string) {
	d.mu.Lock()
	delete(d.m, app)
	d.mu.Unlock()
}

// Get returns app's upstreams.
func (d *Dials) Get(app string) (Pair, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	p, ok := d.m[app]
	return p, ok
}

// Store is the persistence the reconciler needs; *store.DB satisfies it.
type Store interface {
	ListCanaryReleases(ctx context.Context) ([]store.CanaryRelease, error)
	SetCanaryRelease(ctx context.Context, c store.CanaryRelease) error
	SetCanaryStatusReason(ctx context.Context, service, image string, stageIndex int, reason string) (bool, error)
	AdvanceCanaryStage(ctx context.Context, service, image string, fromStage, fromWeight, toStage, toWeight int) (bool, error)
}

// Stats reads cumulative per-upstream counters; ingress.RequestStats satisfies it.
type Stats interface {
	UpstreamTotals() map[string]telemetry.UpstreamStat
}

// Actions are the side effects a decision can trigger. Both must be
// idempotent: a tick that fails half way is simply repeated.
type Actions interface {
	Promote(ctx context.Context, rel store.CanaryRelease) error
	Rollback(ctx context.Context, rel store.CanaryRelease, reason string) error
}

// AdvanceGate is an optional Actions extension: a non-empty reason holds a staged
// canary at its current weight (freeze, protection), so traffic never climbs while blocked.
type AdvanceGate interface {
	AdvanceBlocked(ctx context.Context, rel store.CanaryRelease) string
}

// Signals are the extra rollback inputs beyond edge traffic. Both are optional.
type Signals interface {
	HealthFailures(service string) uint64
	AlertFiring(ctx context.Context, ruleID string) bool
}

var defaultSignals atomic.Pointer[Signals]

// SetDefaultSignals installs the health and alert source; nil removes it.
func SetDefaultSignals(s Signals) {
	if s == nil {
		defaultSignals.Store(nil)
		return
	}
	defaultSignals.Store(&s)
}

type window struct {
	image  string
	stage  int
	pair   Pair
	start  time.Time
	canary Sample
	stable Sample
}

// Reconciler converges staged canaries toward their desired stage. Desired
// state is the release row; the per-stage observation window is the only
// in-memory state and a restart just reopens it.
type Reconciler struct {
	store   Store
	stats   Stats
	dials   *Dials
	actions Actions
	limits  Limits
	// limitsSrc re-reads the global limits each tick so settings apply live.
	limitsSrc func() Limits
	now       func() time.Time
	logger    *slog.Logger
	// judge decides each tick; the built-in stage machine until a decider is wired in.
	judge func(context.Context, Input) Decision
	// background runs a promotion; Run makes it a goroutine, because a promotion may back up data first.
	background func(func())

	mu        sync.Mutex
	windows   map[string]*window
	promoting map[string]bool
}

// NewReconciler builds a reconciler. now may be nil for the wall clock.
func NewReconciler(s Store, stats Stats, dials *Dials, actions Actions, limits Limits, now func() time.Time, logger *slog.Logger) *Reconciler {
	if now == nil {
		now = time.Now
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Reconciler{store: s, stats: stats, dials: dials, actions: actions, limits: limits, now: now, logger: logger, judge: func(_ context.Context, in Input) Decision { return Decide(in) }, windows: make(map[string]*window), promoting: make(map[string]bool), background: func(f func()) { f() }}
}

// SetJudge routes every verdict through j, so a pluggable decider can replace the built-in stage machine.
func (r *Reconciler) SetJudge(j func(context.Context, Input) Decision) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if j != nil {
		r.judge = j
	}
}

// SetLimitsSource makes the global limits live: src is read before each tick.
func (r *Reconciler) SetLimitsSource(src func() Limits) {
	r.mu.Lock()
	r.limitsSrc = src
	r.mu.Unlock()
}

// refreshLimits adopts the live limits and reports the tick to wait next.
func (r *Reconciler) refreshLimits() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.limitsSrc != nil {
		r.limits = r.limitsSrc()
	}
	return r.limits.Tick
}

// Run reconciles every tick until ctx is done.
func (r *Reconciler) Run(ctx context.Context) {
	r.background = func(f func()) { go f() }
	tick := r.refreshLimits()
	t := time.NewTicker(tick)
	defer t.Stop()
	for {
		if next := r.refreshLimits(); next != tick {
			tick = next
			t.Reset(tick)
		}
		if err := r.Reconcile(ctx); err != nil {
			r.logger.WarnContext(ctx, "canary: reconcile failed", slog.String("error", err.Error()))
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func policyOf(rel store.CanaryRelease) Policy {
	return Policy{Stages: rel.Stages, Interval: time.Duration(rel.IntervalSecs) * time.Second, MaxErrorRate: rel.MaxErrorRate, MaxP95Ratio: rel.MaxP95Ratio, Pauses: canarypolicy.PausesFromSecs(rel.PauseSecs)}
}

// Reconcile evaluates every staged canary once.
func (r *Reconciler) Reconcile(ctx context.Context) error {
	releases, err := r.store.ListCanaryReleases(ctx)
	if err != nil {
		return fmt.Errorf("canary: list releases: %w", err)
	}
	live := make(map[string]struct{}, len(releases))
	totals := r.stats.UpstreamTotals()
	var firstErr error
	for _, rel := range releases {
		if !rel.Staged() {
			continue
		}
		live[rel.ServiceName] = struct{}{}
		if err := r.reconcileOne(ctx, rel, totals); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	r.mu.Lock()
	for app := range r.windows {
		if _, ok := live[app]; !ok {
			delete(r.windows, app)
		}
	}
	r.mu.Unlock()
	return firstErr
}

func (r *Reconciler) reconcileOne(ctx context.Context, rel store.CanaryRelease, totals map[string]telemetry.UpstreamStat) error {
	app := rel.ServiceName
	pair, ok := r.dials.Get(app)
	if !ok || rel.Weight <= 0 {
		r.drop(app)
		return nil
	}
	w := r.windowFor(rel, pair, totals)
	in := r.input(rel, w, totals)
	if sig := defaultSignals.Load(); sig != nil {
		in.HealthFailures = (*sig).HealthFailures(rel.CanaryService)
		if in.Limits.AlertRuleID != "" {
			in.AlertFiring = (*sig).AlertFiring(ctx, in.Limits.AlertRuleID)
		}
	}
	d := r.judgeNow(ctx, in)
	switch d.Action {
	case Advance:
		if g, ok := r.actions.(AdvanceGate); ok {
			if why := g.AdvanceBlocked(ctx, rel); why != "" {
				// An operator pause (manual stage or a reason this gate did not write) must stay visible.
				if rel.StatusReason == why || policyOf(rel).PauseFor(rel.StageIndex) == canarypolicy.ManualPause ||
					(rel.StatusReason != "" && !strings.HasPrefix(rel.StatusReason, "held:")) {
					return nil
				}
				// Reason only: a whole-row save would undo an operator weight or stage change made since the read.
				if _, err := r.store.SetCanaryStatusReason(ctx, app, rel.Image, rel.StageIndex, why); err != nil {
					return fmt.Errorf("canary: record hold %q: %w", app, err)
				}
				return nil
			}
		}
		next := rel.StageIndex + 1
		// Guarded on the stage and weight read this tick; if an operator changed it, the next tick rereads.
		if _, err := r.store.AdvanceCanaryStage(ctx, app, rel.Image, rel.StageIndex, rel.Weight, next, policyOf(rel).Weight(next)); err != nil {
			return fmt.Errorf("canary: advance %q: %w", app, err)
		}
		r.drop(app)
	case Promote:
		return r.promote(ctx, rel)
	case Rollback:
		if err := r.actions.Rollback(ctx, rel, d.Reason); err != nil {
			return fmt.Errorf("canary: roll back %q: %w", app, err)
		}
		r.drop(app)
	}
	return nil
}

// promote starts at most one promotion per app. The loop keeps judging meanwhile, so a breach can
// still roll the canary back. The error is only returned when the promotion ran inline.
func (r *Reconciler) promote(ctx context.Context, rel store.CanaryRelease) error {
	app := rel.ServiceName
	r.mu.Lock()
	busy := r.promoting[app]
	r.promoting[app] = true
	r.mu.Unlock()
	if busy {
		return nil
	}
	errs := make(chan error, 1)
	r.background(func() {
		err := r.actions.Promote(ctx, rel)
		if err != nil {
			err = fmt.Errorf("canary: promote %q: %w", app, err)
			r.logger.WarnContext(ctx, "canary: promote failed", slog.String("app", app), slog.String("error", err.Error()))
			// Reason only: a whole-row save would bring back a canary aborted meanwhile.
			if _, serr := r.store.SetCanaryStatusReason(ctx, app, rel.Image, rel.StageIndex, "promote failed: "+errors.Unwrap(err).Error()); serr != nil {
				r.logger.WarnContext(ctx, "canary: record promote failure", slog.String("app", app), slog.String("error", serr.Error()))
			}
		}
		r.mu.Lock()
		delete(r.windows, app)
		delete(r.promoting, app)
		r.mu.Unlock()
		errs <- err
	})
	select {
	case err := <-errs:
		return err
	default:
		return nil
	}
}

func (r *Reconciler) judgeNow(ctx context.Context, in Input) Decision {
	r.mu.Lock()
	j := r.judge
	r.mu.Unlock()
	return j(ctx, in)
}

func (r *Reconciler) drop(app string) {
	r.mu.Lock()
	delete(r.windows, app)
	r.mu.Unlock()
}

func (r *Reconciler) windowFor(rel store.CanaryRelease, pair Pair, totals map[string]telemetry.UpstreamStat) *window {
	r.mu.Lock()
	defer r.mu.Unlock()
	w := r.windows[rel.ServiceName]
	if w == nil || w.image != rel.Image || w.stage != rel.StageIndex || w.pair != pair {
		w = &window{
			image: rel.Image, stage: rel.StageIndex, pair: pair, start: r.now(),
			canary: SampleFrom(totals[pair.Canary]), stable: SampleFrom(totals[pair.Stable]),
		}
		r.windows[rel.ServiceName] = w
	}
	return w
}

func (r *Reconciler) input(rel store.CanaryRelease, w *window, totals map[string]telemetry.UpstreamStat) Input {
	return Input{
		Policy: policyOf(rel), Limits: r.limits, Stage: rel.StageIndex, Elapsed: r.now().Sub(w.start),
		Canary:   SampleFrom(totals[w.pair.Canary]).Sub(w.canary),
		Baseline: SampleFrom(totals[w.pair.Stable]).Sub(w.stable),
	}
}

// Progress is the live view of a staged canary for the dashboard, CLI and MCP.
type Progress struct {
	Stage        int `json:"stage"`
	StageCount   int `json:"stage_count"`
	ElapsedSecs  int `json:"elapsed_secs"`
	IntervalSecs int `json:"interval_secs"`
	// Manual is true while the stage waits for an operator to advance it.
	Manual         bool    `json:"manual,omitempty"`
	CanaryRequests uint64  `json:"canary_requests"`
	CanaryErrRate  float64 `json:"canary_error_rate"`
	CanaryP95MS    float64 `json:"canary_p95_ms"`
	StableRequests uint64  `json:"stable_requests"`
	StableErrRate  float64 `json:"stable_error_rate"`
	StableP95MS    float64 `json:"stable_p95_ms"`
	Next           string  `json:"next"`
	Breaching      bool    `json:"breaching"`
}

// Progress returns the current observation of rel, false when it is not being
// observed (not staged, paused, or not yet receiving traffic).
func (r *Reconciler) Progress(rel store.CanaryRelease) (Progress, bool) {
	if !rel.Staged() {
		return Progress{}, false
	}
	r.mu.Lock()
	w := r.windows[rel.ServiceName]
	r.mu.Unlock()
	if w == nil || w.stage != rel.StageIndex || w.image != rel.Image {
		return Progress{}, false
	}
	in := r.input(rel, w, r.stats.UpstreamTotals())
	d := r.judgeNow(context.Background(), in)
	return Progress{
		Stage: rel.StageIndex + 1, StageCount: len(rel.Stages),
		ElapsedSecs: int(in.Elapsed / time.Second), IntervalSecs: int(max(in.Policy.PauseFor(rel.StageIndex), 0) / time.Second),
		Manual:         in.Policy.PauseFor(rel.StageIndex) == canarypolicy.ManualPause,
		CanaryRequests: in.Canary.Requests, CanaryErrRate: in.Canary.ErrorRate(), CanaryP95MS: in.Canary.P95(),
		StableRequests: in.Baseline.Requests, StableErrRate: in.Baseline.ErrorRate(), StableP95MS: in.Baseline.P95(),
		Next: d.Reason, Breaching: d.Action == Rollback,
	}, true
}

var defaultDials = NewDials()

// DefaultDials is the process-wide record the ingress controller writes and
// the reconciler reads, mirroring ingress.DefaultRequestStats.
func DefaultDials() *Dials { return defaultDials }
