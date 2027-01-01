// Package reconcile implements the core convergence loop: desired state
// in, observed state diffed against it, idempotent and level-triggered
// controllers converge the two. Reconcilers
// never assume they're continuing a previous partial operation: every
// call re-derives what to do from current observed state, which is what
// makes them safe to interrupt and safe to retry.
package reconcile

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/footprint"
)

// Controller manages one resource's convergence from desired to observed
// state. Reconcile must be idempotent: calling it repeatedly with nothing
// changed must be a cheap no-op, and calling it after a previous call was
// interrupted mid-operation must still converge correctly rather than
// double-apply or corrupt state.
type Controller interface {
	// Name identifies the controller in logs and status lookups. Stable
	// across restarts.
	Name() string

	// Reconcile diffs desired against observed state and takes whatever
	// action is needed to converge them. It returns the conditions
	// resulting from this attempt even when it also returns an error;
	// callers should record both.
	Reconcile(ctx context.Context) (Result, error)
}

// Store is optional persistence for reconcile status. Every reconcile
// is required to emit a status condition with a reason string, stored
// and shown in the UI; without a Store, Engine still
// tracks the latest result via LastResult, but only in memory, lost on
// restart. internal/store.DB satisfies this interface structurally, no
// import of internal/store needed here (or that would be a cycle, since
// internal/store already imports this package for the Condition type).
type Store interface {
	UpsertConditions(ctx context.Context, controllerName string, conditions []Condition) error
}

// Engine runs a fixed set of controllers, triggered by Docker events with
// a periodic resync as a safety net for any event the stream missed. This
// push-primary/pull-as-safety-net shape is deliberate: Coolify's own v5
// rearchitecture converged on the same pattern independently.
type Engine struct {
	controllers []Controller
	source      Source
	logger      *slog.Logger
	store       Store // nil is valid: persistence is optional, not required

	mu         sync.RWMutex
	lastResult map[string]Result
	lastErr    map[string]error

	stats        passStats
	costs        costTable
	resyncSource func() time.Duration
	ring         []time.Duration
	slowest      time.Duration
	slowestName  string

	passSlowest     time.Duration
	passSlowestName string

	// nudge lets a caller outside the reconcile loop (internal/api, on a
	// desired-state-changing request) request an immediate ReconcileAll
	// instead of waiting for the next Docker event or resync tick.
	// Buffered 1: a nudge is a level-triggered "something changed, look
	// again" signal, not a queue of individual requests, so any number
	// of Nudge calls between two Run passes collapses into the one
	// ReconcileAll that was already going to happen anyway.
	nudge chan struct{}

	// bootDelays and firstEventDelay schedule extra passes after Run starts
	// and after the first docker event, see SetBootPasses.
	bootDelays      []time.Duration
	firstEventDelay time.Duration

	started atomic.Bool

	guard *Guard

	drainTimeout time.Duration

	requeue requeueState

	pressure          pressureState
	retry             retryLedger
	requeueMaxSource  func() time.Duration
	workersSource     func() int
	kindCapSource     func() int
	retryBudgetSource func() int
	jitter            func(n int64) int64

	persisted  persistLedger
	verdicts   verdictLedger
	fullResync time.Duration
	now        func() time.Time

	workers             int
	keyTimeout          time.Duration
	statusTimeoutSource func() time.Duration
	keyed               func(name string) bool
	qmu                 sync.Mutex
	queue               *keyQueue
	lanes               *Lanes
	laneQueues          map[string]*keyQueue

	eventDriven       atomic.Bool
	eventDrivenSource func() bool
	dmu               sync.Mutex
	dirty             dirtySet
	idle              map[string]idleState

	lag lagLedger

	timerMu   sync.Mutex
	keyTimers map[string]*time.Timer // the pending KeyOnly requeue of each controller
}

// Source dynamically supplies the current set of controllers to reconcile,
// called once per pass immediately before those controllers run. A Source
// re-derives its controller set from live desired state every call, the
// same level-triggered principle every controller in this codebase already
// follows for its own resource: nothing about which apps or databases
// exist is remembered between calls, everything is re-derived from what's
// in the store right now. This is how the engine goes from a fixed set of
// controllers built once at startup to one controller per app and per
// database, appearing and disappearing as desired state changes, without
// a restart.
type Source func(ctx context.Context) ([]Controller, error)

// NewEngine builds an Engine over the given controllers. Order is
// preserved for each ReconcileAll pass but controllers must not depend on
// each other's side effects within a single pass: that's what makes
// per-resource-type controllers safe to reason about independently.
func NewEngine(logger *slog.Logger, controllers ...Controller) *Engine {
	// build: 61b8765d1a5f
	if logger == nil {
		logger = slog.Default()
	}
	return &Engine{
		controllers: controllers,
		logger:      logger,
		lastResult:  make(map[string]Result, len(controllers)),
		lastErr:     make(map[string]error, len(controllers)),
		nudge:       make(chan struct{}, 1),
		guard:       NewGuard(GuardConfigFromEnv(os.Getenv)),
		fullResync:  FullResyncFromEnv(os.Getenv),
		now:         time.Now,
		workers:     WorkersFromEnv(os.Getenv),
		keyTimeout:  KeyTimeoutFromEnv(os.Getenv),
	}
}

// SetKeyed marks which dynamic controllers may run on the keyed worker pool
// when more than one worker is configured. Call it before Run.
func (e *Engine) SetKeyed(keyed func(name string) bool) { e.keyed = keyed }

// SetWorkers overrides EnvWorkers and EnvKeyTimeout. Call it before Run.
func (e *Engine) SetWorkers(n int, keyTimeout time.Duration) {
	e.workers = max(1, min(n, maxWorkers))
	if keyTimeout > 0 {
		e.keyTimeout = keyTimeout
	}
}

func (e *Engine) concurrent(name string) bool {
	return e.workers > 1 && e.keyed != nil && e.keyed(name)
}

// keyQueueFor starts the pool on first use; its context keeps ctx's values but
// not its cancellation, so a pass ending never cuts another app's reconcile.
func (e *Engine) keyQueueFor(ctx context.Context) *keyQueue {
	e.qmu.Lock()
	defer e.qmu.Unlock()
	if e.queue == nil {
		e.queue = newKeyQueue(ctx, e.workers, e.keyTimeout, e.reconcileKeyed)
		e.queue.capFn, e.queue.slowFn = e.kindCap, e.isSlow
	}
	e.queue.resize(e.workerTarget())
	return e.queue
}

func (e *Engine) reconcileKeyed(ctx context.Context, c Controller) {
	result := e.runOne(ctx, c, true)
	if ctx.Err() == context.DeadlineExceeded {
		e.logger.Warn("reconcile cut at the per-app time limit", slog.String("controller", c.Name()), slog.Duration("limit", e.keyTimeout))
	}
	if result.KeyOnly && result.RequeueAfter > 0 {
		name := c.Name()
		e.afterKey(name, result.RequeueAfter, func() { e.requeueKey(name) })
	}
}

// afterKey runs fn once after d, replacing name's pending timer, so runs caused by outside nudges
// never start a second chain of requeues.
func (e *Engine) afterKey(name string, d time.Duration, fn func()) {
	e.timerMu.Lock()
	defer e.timerMu.Unlock()
	if old := e.keyTimers[name]; old != nil {
		old.Stop()
	}
	if e.keyTimers == nil {
		e.keyTimers = map[string]*time.Timer{}
	}
	var t *time.Timer
	t = time.AfterFunc(d, func() {
		e.timerMu.Lock()
		if e.keyTimers[name] == t {
			delete(e.keyTimers, name)
		}
		e.timerMu.Unlock()
		fn()
	})
	e.keyTimers[name] = t
}

// requeueKey re-adds name with the controller the latest pass built, so a
// timer never revives an instance bound to state that has since changed.
func (e *Engine) requeueKey(name string) {
	// Only the queue that last took name still holds its controller.
	for _, q := range e.queues() {
		q.requeue(name, e.now())
	}
}

// stopQueue drains every queue for at most drain and waits for their workers.
func (e *Engine) stopQueue(drain time.Duration) {
	qs := e.queues()
	e.qmu.Lock()
	e.queue, e.laneQueues = nil, nil
	e.qmu.Unlock()
	var wg sync.WaitGroup
	for _, q := range qs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			q.close(drain)
		}()
	}
	wg.Wait()
}

// SetFullResync overrides how long an unchanged status skips its database write. Call it before Run.
func (e *Engine) SetFullResync(d time.Duration) {
	if d > 0 {
		e.fullResync = d
	}
}

// Guard returns the storm protection state for the health page and its Fix.
func (e *Engine) Guard() *Guard { return e.guard }

// SetDrainTimeout lets a reconcile pass that is running when Run's context ends
// finish, for at most d, instead of being cut mid-operation. Zero keeps the
// old behavior of cancelling the pass with the context.
func (e *Engine) SetDrainTimeout(d time.Duration) { e.drainTimeout = d }

// SetBootPasses schedules extra passes at each delay after Run starts, and one
// firstEvent after the first docker event. After a host reboot Docker may
// publish loopback ports after the first pass, and only the resync tick would
// otherwise correct the routes. Zero or negative values are skipped.
func (e *Engine) SetBootPasses(afterStart []time.Duration, firstEvent time.Duration) {
	e.bootDelays = afterStart
	e.firstEventDelay = firstEvent
}

// pass runs one ReconcileAll that survives a shutdown signal for drainTimeout.
func (e *Engine) pass(ctx context.Context) {
	if e.drainTimeout <= 0 {
		e.ReconcileAll(ctx)
		return
	}
	pctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	done := make(chan struct{})
	go func() {
		select {
		case <-done:
		case <-ctx.Done():
			t := time.NewTimer(e.drainTimeout)
			defer t.Stop()
			select {
			case <-done:
			case <-t.C:
				e.logger.Warn("reconcile pass cut at the shutdown drain limit", slog.Duration("limit", e.drainTimeout))
				cancel()
			}
		}
	}()
	e.ReconcileAll(pctx)
	close(done)
	cancel()
}

// SetGuard replaces the default storm protection. Call it before Run.
func (e *Engine) SetGuard(g *Guard) { e.guard = g }

// Started reports whether Run has begun; it stays true after Run returns.
func (e *Engine) Started() bool { return e.started.Load() }

// Nudge requests an immediate ReconcileAll pass on the next Run
// iteration, instead of waiting for the next Docker event or
// resyncInterval tick. Safe to call from any goroutine, including
// concurrently with Run and with other Nudge calls; a full buffer means
// a pass is already pending, so this never blocks. Reconcile's own
// idempotent, level-triggered contract is what makes an extra,
// unscheduled pass always safe to run.
func (e *Engine) Nudge() {
	e.markAllDirty()
	e.nudgeOnly()
}

// nudgeOnly queues a pass without dirtying anything, for callers that mark
// exactly what changed first.
func (e *Engine) nudgeOnly() {
	select {
	case e.nudge <- struct{}{}:
	default:
	}
}

// NudgeController closes name's breaker and requests an immediate pass, for a
// change (such as a new probe) that makes retrying a failing controller worthwhile now.
func (e *Engine) NudgeController(name string) {
	e.resetBackoff(name)
	e.markControllerDirty(name)
	e.nudgeOnly()
}

// resetBackoff drops everything that delays name because of earlier failures.
func (e *Engine) resetBackoff(name string) {
	e.guard.Reset(name)
	e.retry.reset(name)
	e.scheduleRequeue(name, 0)
}

type revised struct {
	Controller
	revision string
}

func (r revised) Revision() string { return r.revision }

// WithRevision tags c with the desired-state revision it was built from. When
// the revision moves, failures of the old one no longer hold the new one back.
func WithRevision(c Controller, revision string) Controller {
	return revised{Controller: c, revision: revision}
}

// SetStore attaches persistence for reconcile status. Call it once before
// Run, if at all; not safe to call concurrently with reconciles in flight.
func (e *Engine) SetStore(s Store) {
	e.store = s
}

// SetSource attaches a dynamic controller source, reconciled in addition
// to the fixed controllers NewEngine was built with. Call it once before
// Run, if at all; not safe to call concurrently with reconciles in flight.
func (e *Engine) SetSource(s Source) {
	e.source = s
}

// ReconcileAll runs every controller once: first the fixed set NewEngine
// was built with, then whatever the Source currently reports, if one is
// set. A single controller failing does not stop the others from running:
// one broken resource should never block convergence of everything else.
// A Source error is logged and skipped for this pass rather than treated
// as fatal, since the next tick or event re-derives the set again anyway.
func (e *Engine) ReconcileAll(ctx context.Context) {
	start := time.Now()
	n := len(e.controllers)
	defer func() { e.recordPass(start, n) }()
	live := make(map[string]struct{}, n)
	for _, c := range e.controllers {
		live[c.Name()] = struct{}{}
		e.reconcileOne(ctx, c)
	}
	if e.source == nil {
		return
	}
	dynamic, err := e.source(ctx)
	if err != nil {
		e.logger.Error("listing dynamic controllers failed", slog.String("error", err.Error()))
		return
	}
	dirty := e.takeDirty()
	eventDriven := e.eventDrivenOn()
	n += len(dynamic)
	for _, c := range dynamic {
		live[c.Name()] = struct{}{}
		if r, ok := c.(interface{ Revision() string }); ok && e.guard.Revise(c.Name(), r.Revision()) {
			e.resetBackoff(c.Name())
		}
		if e.idleSkippable(c, dirty, eventDriven) {
			continue
		}
		if q := e.queueFor(ctx, c.Name()); q != nil {
			q.add(c, e.now())
			continue
		}
		e.reconcileOne(ctx, c)
	}
	for _, q := range e.queues() {
		q.retain(live)
	}
	e.retainLanes(live)
	e.retainPressure(live)
	e.persisted.forget(live)
	e.forgetIdle(live)
	e.lag.forget(live)
}

// safeReconcile turns a controller panic into an error so one broken resource cannot crash the process.
func (e *Engine) safeReconcile(ctx context.Context, c Controller) (result Result, panicked bool, err error) {
	defer func() {
		if r := recover(); r != nil {
			panicked = true
			err = fmt.Errorf("controller %s panicked: %v", c.Name(), r)
			e.logger.Error("reconcile panicked", slog.String("controller", c.Name()), slog.String("diag", "6e65ba38c0ef"), slog.String("stack", string(debug.Stack())))
		}
	}()
	result, err = c.Reconcile(ctx)
	return result, false, err
}

func (e *Engine) reconcileOne(ctx context.Context, c Controller) {
	e.runOne(ctx, c, false)
}

// runOne reconciles c once; keyed says a KeyOnly requeue is the caller's to schedule.
func (e *Engine) runOne(ctx context.Context, c Controller, keyed bool) Result {
	if !e.guard.Before(c.Name()) {
		// A tripped breaker is a failing controller, not a missed reconcile.
		if e.guard.BreakerOpen(c.Name()) {
			e.lag.observed(c.Name(), time.Now(), true)
		}
		return Result{}
	}
	start := time.Now()
	result, panicked, err := e.safeReconcile(ctx, c)
	e.guard.After(c.Name(), err, panicked)
	e.recordOutcome(c.Name(), err != nil || panicked)
	e.retry.observe(c.Name(), time.Since(start), err != nil || panicked)
	defer func() { e.lag.observed(c.Name(), start, true) }()
	dur := time.Since(start)
	e.recordController(c.Name(), dur)
	e.costs.add(c.Name(), dur, err != nil || panicked)
	e.recordIdle(c.Name(), result, err, panicked)

	e.mu.Lock()
	e.lastResult[c.Name()] = result
	e.lastErr[c.Name()] = err
	e.mu.Unlock()
	switch {
	case keyed && result.KeyOnly:
		e.scheduleRequeue(c.Name(), 0)
	case result.KeyOnly && result.RequeueAfter > 0:
		// Single worker: same fixed delay, no backoff growth while a candidate is inside its readiness budget.
		e.scheduleRequeue(c.Name(), 0)
		name := c.Name()
		e.afterKey(name, result.RequeueAfter, func() {
			e.markControllerDirty(name)
			e.nudgeOnly()
		})
	default:
		e.scheduleRequeue(c.Name(), result.RequeueAfter)
	}

	// Persisting status is best-effort and secondary to the reconcile
	// itself: a database hiccup must never stop the controller from
	// converging the actual resource, so a store failure is logged, not
	// propagated as this reconcile's error.
	// An unchanged status is rewritten only when the full resync is due: the
	// row's updated_at then still proves the controller is being reconciled.
	changed, stored := true, true
	if e.store != nil && len(result.Conditions) > 0 {
		now := e.now()
		sig, gen, due := e.persisted.due(c.Name(), result.Conditions, now, e.fullResync)
		changed = due
		if due {
			// A reconcile cut at its time limit leaves ctx dead; its failure must still be stored.
			sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), e.statusWriteTimeout())
			serr := e.store.UpsertConditions(sctx, c.Name(), RedactConditions(result.Conditions))
			cancel()
			if serr != nil {
				stored = false
				e.logger.Error("persisting reconcile status failed",
					slog.String("controller", c.Name()),
					slog.String("error", serr.Error()),
				)
			} else {
				e.persisted.record(c.Name(), sig, gen, now)
			}
		}
	}
	// Recorded after the write, so a reader of the stored status already sees this verdict.
	e.verdicts.record(c.Name(), start, time.Now(), stored && err == nil && resultReady(result))

	attrs := []any{
		slog.String("controller", c.Name()),
		slog.Duration("duration", dur),
	}
	for _, cond := range result.Conditions {
		attrs = append(attrs,
			slog.Group(cond.Type,
				slog.String("status", string(cond.Status)),
				slog.String("reason", cond.Reason),
			),
		)
	}

	if err != nil {
		e.logger.Error("reconcile failed", append(attrs, slog.String("error", err.Error()))...)
		return result
	}
	if changed {
		e.logger.Info("reconciled", attrs...)
		return result
	}
	e.logger.Debug("reconciled", attrs...)
	return result
}

// LastResult returns the most recent Result and error for a controller by
// name, for status reporting. The zero Result and a nil error are
// returned if the controller has never run.
func (e *Engine) LastResult(name string) (Result, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.lastResult[name], e.lastErr[name]
}

// Run reconciles once immediately, then keeps reconciling on every
// incoming Docker event and on every resyncInterval tick, until ctx is
// cancelled or the event stream closes. Interrupting Run at any point is
// safe: nothing here holds a lock across a reconcile, so the next Run
// (or a fresh process) picks up wherever observed state actually is.
func (e *Engine) Run(ctx context.Context, events <-chan docker.Event, resyncInterval time.Duration) error {
	e.started.Store(true)
	e.logger.Info("reconcile engine starting",
		slog.Int("controllers", len(e.controllers)),
		slog.Duration("resync_interval", resyncInterval),
	)

	loop := footprint.Track("reconcile pass", resyncInterval)
	defer loop.Active()()
	pass := func() {
		start := time.Now()
		e.pass(ctx)
		loop.Observe(start, nil)
	}
	pass()

	for _, d := range e.bootDelays {
		if d > 0 {
			t := time.AfterFunc(d, e.Nudge)
			defer t.Stop()
		}
	}
	firstEventSeen := false

	ticker := time.NewTicker(resyncInterval)
	defer ticker.Stop()

	// A burst of events past the pass budget collapses into one deferred pass: level-triggered, so nothing is lost.
	var deferTimer *time.Timer
	var deferC <-chan time.Time
	defer func() {
		if deferTimer != nil {
			deferTimer.Stop()
		}
	}()
	trigger := func() {
		ok, wait := e.guard.AllowPass()
		if !ok {
			if deferC == nil {
				deferTimer = time.NewTimer(wait)
				deferC = deferTimer.C
			}
			return
		}
		if deferC != nil {
			deferTimer.Stop()
			deferC = nil
		}
		pass()
	}

	var firstEventTimer *time.Timer
	defer func() {
		if firstEventTimer != nil {
			firstEventTimer.Stop()
		}
	}()
	onEvent := func(ev docker.Event) {
		if !firstEventSeen {
			firstEventSeen = true
			if e.firstEventDelay > 0 {
				firstEventTimer = time.AfterFunc(e.firstEventDelay, e.Nudge)
			}
		}
		e.markContainerDirty(ev.ContainerName)
		e.logger.Debug("event triggered reconcile",
			slog.String("container", ev.ContainerName),
			slog.String("action", string(ev.Action)),
		)
	}

	for {
		select {
		case <-ctx.Done():
			e.logger.Info("reconcile engine stopping", slog.String("reason", ctx.Err().Error()))
			e.stopQueue(e.drainTimeout)
			return ctx.Err()

		case <-ticker.C:
			e.logger.Debug("resync tick")
			e.retry.unparkAll()
			resyncInterval = e.refreshResync(ticker, resyncInterval)
			trigger()

		case <-deferC:
			deferC = nil
			trigger()

		case <-e.nudge:
			e.logger.Debug("nudge triggered reconcile")
			events = drainPending(ctx, events, e.nudge, onEvent, e.logger)
			trigger()

		case ev, ok := <-events:
			if !ok {
				e.logger.Warn("docker event stream closed, continuing on resync ticker alone")
				events = nil // avoid a hot loop selecting on a closed, always-ready channel
				continue
			}
			onEvent(ev)
			events = drainPending(ctx, events, e.nudge, onEvent, e.logger)
			trigger()
		}
	}
}

// maxDrainPerPass bounds one drain so the ticker and shutdown are never starved.
const maxDrainPerPass = 1024

// drainPending consumes queued events and a pending nudge without blocking so
// a burst runs one pass. It returns nil once the event stream is closed.
func drainPending(ctx context.Context, events <-chan docker.Event, nudge <-chan struct{}, onEvent func(docker.Event), logger *slog.Logger) <-chan docker.Event {
	for i := 0; i < maxDrainPerPass; i++ {
		select {
		case <-ctx.Done():
			return events
		case <-nudge:
		case ev, ok := <-events:
			if !ok {
				logger.Warn("docker event stream closed, continuing on resync ticker alone")
				return nil
			}
			onEvent(ev)
		default:
			return events
		}
	}
	return events
}
