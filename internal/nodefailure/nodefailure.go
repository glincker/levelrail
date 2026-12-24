// Package nodefailure is the opt-in, deterministic policy for nodes that stay
// unreachable: it reschedules stateless apps, never moves anything holding
// node-local data, and fences stale copies when the node returns.
package nodefailure

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/placement"
	"github.com/glincker/levelrail/internal/store"
)

// Resource is one app or database placed on a node.
type Resource struct {
	Kind    string
	Name    string
	Volumes []string
	// Priority ranks the workload for evacuation, higher first. Needs is what it asks for.
	Priority int
	Needs    placement.Resources
}

// Config holds the control plane defaults a per-node policy overrides.
type Config struct {
	Mode  string
	Grace time.Duration
	// WindowsGrace is the default for Windows nodes, often desktops that sleep (ADR 093).
	WindowsGrace time.Duration
	RecoveryHold time.Duration
	Interval     time.Duration
}

// ConfigFromEnv reads APP_NODE_FAILURE_MODE (off, notify, auto), APP_NODE_FAILURE_GRACE,
// APP_NODE_FAILURE_GRACE_WINDOWS, APP_NODE_FAILURE_RECOVERY_HOLD and APP_NODE_FAILURE_INTERVAL.
// The default mode is off.
func ConfigFromEnv(lookup func(string) (string, bool)) Config {
	cfg := Config{Mode: store.NodeFailureModeOff, Grace: 5 * time.Minute, WindowsGrace: 30 * time.Minute, RecoveryHold: 2 * time.Minute, Interval: 15 * time.Second}
	if v, ok := lookup("APP_NODE_FAILURE_MODE"); ok && store.IsNodeFailureMode(v) {
		cfg.Mode = v
	}
	set := func(key string, dst *time.Duration) {
		if v, ok := lookup(key); ok {
			if d, err := time.ParseDuration(v); err == nil && d > 0 {
				*dst = d
			}
		}
	}
	set("APP_NODE_FAILURE_GRACE", &cfg.Grace)
	set("APP_NODE_FAILURE_GRACE_WINDOWS", &cfg.WindowsGrace)
	set("APP_NODE_FAILURE_RECOVERY_HOLD", &cfg.RecoveryHold)
	set("APP_NODE_FAILURE_INTERVAL", &cfg.Interval)
	return cfg
}

// Store is the persistence surface the controller needs; *store.DB satisfies it.
type Store interface {
	ListNodes(ctx context.Context) ([]store.Node, error)
	GetNode(ctx context.Context, id string) (*store.Node, error)
	SetNodeSchedulable(ctx context.Context, id string, schedulable bool) error
	GetNodeFailurePolicy(ctx context.Context, nodeID string) (store.NodeFailurePolicy, error)
	SetNodeFailurePolicy(ctx context.Context, p store.NodeFailurePolicy) error
	GetNodeFailureState(ctx context.Context, nodeID string) (*store.NodeFailureState, error)
	ListNodeFailureStates(ctx context.Context) (map[string]store.NodeFailureState, error)
	SaveNodeFailureState(ctx context.Context, s store.NodeFailureState) error
	DeleteNodeFailureState(ctx context.Context, nodeID string) error
}

// Executor acts on the platform. Placement, teardown and audit stay with the caller.
type Executor interface {
	IsLocal(nodeID string) bool
	Resources(ctx context.Context, nodeID string) ([]Resource, error)
	NodeOf(ctx context.Context, kind, name string) (string, error)
	// PickTarget chooses a healthy node for res; commit false must not record anything.
	PickTarget(ctx context.Context, res Resource, fromNodeID string, commit bool) (string, error)
	Place(ctx context.Context, kind, name, nodeID string) error
	// Fence stops the stale copy of a resource on nodeID.
	Fence(ctx context.Context, kind, name, nodeID string) error
	Audit(ctx context.Context, action, detail string)
}

// Errors returned to operators.
var (
	ErrNodeHealthy   = errors.New("nodefailure: node is reachable")
	ErrNoFailure     = errors.New("nodefailure: node has no failure in progress")
	ErrNoSuchAction  = errors.New("nodefailure: no such resource on this node's failure list")
	ErrAlreadyMoved  = errors.New("nodefailure: this resource already moved off the failed node")
	ErrStillStopping = errors.New("nodefailure: the old copy is still being stopped on that node, try again when it is done")
)

type resourceKey struct{ kind, name string }

// Controller converges every node's failure state each tick; it is level-triggered and idempotent.
type Controller struct {
	// sem serializes every load, change and save of failure state. A channel, so a waiting request can give up.
	sem chan struct{}
	// fencing maps a resource to the node its stale copy is being stopped on. Guarded by sem.
	fencing map[resourceKey]string
	store   Store
	exec    Executor
	cfg     Config
	logger  *slog.Logger
	now     func() time.Time
	// started is when this process began listening for heartbeats.
	started time.Time
	judge   JudgeFunc
	plan    PlanFunc
	reopen  func(ctx context.Context, nodeID string) error
}

// Option configures a Controller.
type Option func(*Controller)

// WithClock overrides the clock for tests.
func WithClock(now func() time.Time) Option { return func(c *Controller) { c.now = now } }

// WithJudge replaces the node judge, for a pluggable decider.
func WithJudge(j JudgeFunc) Option { return func(c *Controller) { c.judge = j } }

// WithPlanner replaces the evacuation classifier, for a pluggable decider.
func WithPlanner(p PlanFunc) Option { return func(c *Controller) { c.plan = p } }

// WithReopen replaces how a recovered node is opened again, for a caller that may have to keep it closed.
func WithReopen(open func(ctx context.Context, nodeID string) error) Option {
	return func(c *Controller) { c.reopen = open }
}

// New builds a Controller.
func New(s Store, e Executor, cfg Config, logger *slog.Logger, opts ...Option) *Controller {
	c := &Controller{sem: make(chan struct{}, 1), fencing: map[resourceKey]string{}, store: s, exec: e, cfg: cfg, logger: logger, now: time.Now,
		judge:  func(_ context.Context, f Facts) (Verdict, error) { return Judge(f), nil },
		plan:   func(_ context.Context, _ string, rs []Resource) ([]Step, error) { return ClassifyAll(rs), nil },
		reopen: func(ctx context.Context, nodeID string) error { return s.SetNodeSchedulable(ctx, nodeID, true) }}
	for _, o := range opts {
		o(c)
	}
	c.started = c.now()
	return c
}

// Run ticks until ctx is done. It schedules ticks on a timer and returns at once.
func (c *Controller) Run(ctx context.Context) {
	footprint.After(ctx, 0, c.cfg.Interval, c.Tick)
}

// Tick evaluates every node once.
func (c *Controller) Tick(ctx context.Context) {
	nodes, err := c.store.ListNodes(ctx)
	if err != nil {
		c.logger.Error("nodefailure: list nodes failed", slog.String("error", err.Error()))
		return
	}
	for i := range nodes {
		if c.exec.IsLocal(nodes[i].ID) || nodes[i].Status == store.NodeStatusPending {
			continue
		}
		if err := c.tickNode(ctx, nodes[i].ID); err != nil {
			c.logger.Error("nodefailure: process node failed", slog.String("node_id", nodes[i].ID), slog.String("error", err.Error()))
		}
	}
}

// tickNode locks per node, so an operator request never waits for the whole fleet.
func (c *Controller) tickNode(ctx context.Context, nodeID string) error {
	unlock, err := c.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	// Read again under the lock: the node may have reported or been removed while this waited.
	n, err := c.store.GetNode(ctx, nodeID)
	if errors.Is(err, store.ErrNodeNotFound) {
		return nil
	} else if err != nil {
		return err
	}
	return c.process(ctx, *n)
}

// lock is not reentrant: only Tick, MarkLost and Resolve take it, and an Executor must never call them.
func (c *Controller) lock(ctx context.Context) (func(), error) {
	select {
	case c.sem <- struct{}{}:
		return func() { <-c.sem }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Classify says what a failure of the node holding r means for r.
func Classify(r Resource) (class, reason string) {
	switch {
	case r.Kind == store.NodeMoveKindDatabase:
		return store.NodeFailureClassDecision, "database data lives on the failed node"
	case len(r.Volumes) > 0:
		return store.NodeFailureClassDecision, "node-local volumes: " + strconv.Itoa(len(r.Volumes)) + " on the failed node"
	}
	return store.NodeFailureClassReschedule, "stateless, can start on a healthy node"
}

// policy is the node's override, else the default; a Windows node gets the
// longer default so a desktop that sleeps overnight does not lose its apps.
func (c *Controller) policy(ctx context.Context, n store.Node) (mode string, grace time.Duration, err error) {
	p, err := c.store.GetNodeFailurePolicy(ctx, n.ID)
	if err != nil {
		return "", 0, err
	}
	mode, grace = c.cfg.Mode, c.cfg.Grace
	if n.AgentOS == "windows" && c.cfg.WindowsGrace > 0 {
		grace = c.cfg.WindowsGrace
	}
	if p.Mode != "" {
		mode = p.Mode
	}
	if p.GraceSeconds > 0 {
		grace = time.Duration(p.GraceSeconds) * time.Second
	}
	return mode, grace, nil
}

func silentFor(n store.Node, now time.Time) (time.Duration, bool) {
	if n.LastSeenAt == nil {
		return 0, false
	}
	return now.Sub(*n.LastSeenAt), true
}

func (c *Controller) unreachable(n store.Node, grace time.Duration) bool {
	d, seen := silentFor(n, c.now())
	return !seen || d > grace
}

// Facts is everything a judge needs about one node; durations are nanoseconds so no precision is lost.
type Facts struct {
	NodeID            string
	OS                string
	SilentNanos       int64
	Seen              bool
	Mode              string
	GraceNanos        int64
	Phase             string
	HasState          bool
	RecoveringNanos   int64
	RecoveryHoldNanos int64
	AllFenced         bool
}

// Verdict is a judge's typed answer. Phase is the next phase, empty when no failure state should exist.
type Verdict struct {
	Phase  string
	Act    bool
	Clear  bool
	Reason string
}

// Step is the class a failure of the node gives one resource.
type Step struct {
	Kind, Name, Class, Reason string
}

// JudgeFunc is a decision point: it returns a typed verdict and the server keeps all state.
type JudgeFunc func(ctx context.Context, f Facts) (Verdict, error)

// PlanFunc classifies the resources of a failing node; the server executes the result.
type PlanFunc func(ctx context.Context, nodeID string, rs []Resource) ([]Step, error)

// ValidPhase reports whether p is a phase a verdict may name.
func ValidPhase(p string) bool {
	switch p {
	case "", store.NodeFailurePhaseUnreachable, store.NodeFailurePhaseRecovering, store.NodeFailurePhaseLost:
		return true
	}
	return false
}

// Judge is the built-in judgment: grace, mode and recovery hold decide the next phase.
func Judge(f Facts) Verdict {
	grace := time.Duration(f.GraceNanos)
	if f.Seen && time.Duration(f.SilentNanos) <= grace {
		if !f.HasState {
			return Verdict{}
		}
		return Verdict{Phase: store.NodeFailurePhaseRecovering, Clear: f.AllFenced && f.RecoveringNanos >= f.RecoveryHoldNanos}
	}
	auto := f.Mode == store.NodeFailureModeAuto
	if !f.HasState {
		if f.Mode == store.NodeFailureModeOff {
			return Verdict{}
		}
		return Verdict{Phase: store.NodeFailurePhaseUnreachable, Act: auto, Reason: fmt.Sprintf("no heartbeat for over %s", grace)}
	}
	phase := f.Phase
	if phase == store.NodeFailurePhaseRecovering {
		phase = store.NodeFailurePhaseUnreachable
	}
	return Verdict{Phase: phase, Act: auto || phase == store.NodeFailurePhaseLost}
}

// ClassifyAll is the built-in plan: one Classify per resource.
func ClassifyAll(rs []Resource) []Step {
	out := make([]Step, 0, len(rs))
	for _, r := range rs {
		class, reason := Classify(r)
		out = append(out, Step{Kind: r.Kind, Name: r.Name, Class: class, Reason: reason})
	}
	return out
}

// classify asks the planner once for rs and returns pending actions in rs order; an
// incomplete or unknown answer is an error so nothing is acted on.
func (c *Controller) classify(ctx context.Context, nodeID string, rs []Resource) ([]store.NodeFailureAction, error) {
	if len(rs) == 0 {
		return nil, nil
	}
	steps, err := c.plan(ctx, nodeID, rs)
	if err != nil {
		return nil, fmt.Errorf("plan evacuation of %s: %w", nodeID, err)
	}
	by := make(map[string]Step, len(steps))
	for _, s := range steps {
		if s.Class != store.NodeFailureClassReschedule && s.Class != store.NodeFailureClassDecision {
			return nil, fmt.Errorf("plan evacuation of %s: unknown class %q", nodeID, s.Class)
		}
		by[s.Kind+"/"+s.Name] = s
	}
	for _, r := range rs {
		if _, ok := by[r.Kind+"/"+r.Name]; !ok {
			return nil, fmt.Errorf("plan evacuation of %s: no step for %s %s", nodeID, r.Kind, r.Name)
		}
	}
	// The plan's order is the decider's priority order, so actions follow it, not the input order.
	out := make([]store.NodeFailureAction, 0, len(rs))
	seen := make(map[string]bool, len(rs))
	for _, s := range steps {
		key := s.Kind + "/" + s.Name
		if seen[key] || !hasResource(rs, s.Kind, s.Name) {
			continue
		}
		seen[key] = true
		out = append(out, store.NodeFailureAction{Kind: s.Kind, Name: s.Name, Class: s.Class, Status: store.NodeFailureActionPending, Reason: s.Reason})
	}
	return out, nil
}

func (c *Controller) facts(n store.Node, mode string, grace time.Duration, st *store.NodeFailureState) Facts {
	silent, seen := silentFor(n, c.now())
	f := Facts{NodeID: n.ID, OS: n.AgentOS, SilentNanos: int64(silent), Seen: seen, Mode: mode, GraceNanos: int64(grace),
		HasState: st != nil, RecoveryHoldNanos: int64(c.cfg.RecoveryHold)}
	if st != nil {
		f.Phase = st.Phase
		if st.RecoveringAt != nil {
			f.RecoveringNanos = int64(c.now().Sub(*st.RecoveringAt))
		}
	}
	return f
}

func hasResource(rs []Resource, kind, name string) bool {
	for _, r := range rs {
		if r.Kind == kind && r.Name == name {
			return true
		}
	}
	return false
}
