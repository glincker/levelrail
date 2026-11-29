package application

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

// SpreadSub is one node's share of a spread service, a *Controller in practice.
type SpreadSub interface {
	Reconcile(ctx context.Context) (reconcile.Result, error)
	Teardown(ctx context.Context) error
}

// SpreadDeps wires a SpreadController without tying it to boot code.
type SpreadDeps struct {
	Store ServiceStore
	// Plan returns the node of each replica index, or nil to keep every replica on NodeID.
	Plan func(ctx context.Context, svc *store.DesiredService) ([]string, string)
	// Commit persists ReplicaNodes (nil clears it) once the new nodes are proven ready.
	Commit func(ctx context.Context, name string, nodes []string) error
	// Build makes a node's controller: nil indexes means every replica, empty means cleanup only.
	// rec must be installed last so it wins over any real deploy recorder.
	Build func(node string, indexes []int, rec DeployRecorder) SpreadSub
	// Recorder receives one deploy record per rollout, however many nodes deployed.
	Recorder DeployRecorder
	// Pending lists nodes that still hold replicas from an earlier plan, for cleanup retries.
	Pending func() []string
	// Track stores a node a pass deploys to before it is committed, or a committed node the plan
	// drops, so a later plan or a restart still cleans it. A Track error stops the pass before any deploy.
	// Untrack forgets it. Begin resets per-pass state with the plan's nodes.
	Track   func(node string) error
	Untrack func(node string)
	Begin   func(planNodes []string)
	// KnownNode reports whether a node still has a row; stale nodes without one are skipped. Nil means all do.
	KnownNode func(node string) bool
	// NextRetry is the wait until the earliest cleanup row is due again, 0 when none waits.
	NextRetry func() time.Duration
	// Hooks keeps the owed post-deploy hook flag across the per-pass controller rebuild. Nil keeps it on the wrapper.
	Hooks *SpreadHookState
}

// SpreadHookState holds, per service, a post-deploy hook that deployed but still waits for a commit.
type SpreadHookState struct {
	mu   sync.Mutex
	owed map[string]bool
}

// NewSpreadHookState returns an empty state to share between passes.
func NewSpreadHookState() *SpreadHookState { return &SpreadHookState{owed: map[string]bool{}} }

func (h *SpreadHookState) get(name string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.owed[name]
}

func (h *SpreadHookState) set(name string, v bool) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	prev := h.owed[name]
	if v {
		h.owed[name] = true
	} else {
		delete(h.owed, name)
	}
	return prev
}

// spreadFinisher is the optional second step of a sub: it runs once the plan is committed.
type spreadFinisher interface {
	FinishSpread(ctx context.Context) error
}

// hookDeferrer lets the wrapper carry a post-deploy hook across passes: a sub reports it owes one,
// and a later pass that finally commits hands it back.
type hookDeferrer interface {
	HookPending() bool
	OweHook()
}

// replicaKeeper lets a sub spare replicas that the committed placement still puts on its node.
type replicaKeeper interface{ KeepReplicas(indexes []int) }

// SpreadController runs one service as per-node sub controllers under a single status.
type SpreadController struct {
	name string
	deps SpreadDeps

	mu        sync.Mutex
	lastNodes []string
	hookOwed  bool // a pass deployed but a node failed, so the hook still waits for the commit
}

// NewSpreadController builds the wrapper for serviceName.
func NewSpreadController(serviceName string, deps SpreadDeps) *SpreadController {
	return &SpreadController{name: serviceName, deps: deps}
}

// Name keeps the plain application identity so status readers need no change.
func (s *SpreadController) Name() string { return ControllerName(s.name) }

type spreadGroup struct {
	node    string
	indexes []int
}

// deployCapture counts deploy events from the subs so the wrapper records one.
type deployCapture struct {
	mu sync.Mutex
	n  int
}

func (d *deployCapture) RecordDeploy(context.Context, string, time.Time) error {
	d.mu.Lock()
	d.n++
	d.mu.Unlock()
	return nil
}

func (d *deployCapture) count() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.n
}

// Reconcile implements reconcile.Controller.
func (s *SpreadController) Reconcile(ctx context.Context) (reconcile.Result, error) {
	svc, err := s.deps.Store.GetDesiredService(ctx, s.name)
	if errors.Is(err, store.ErrServiceNotFound) {
		return unknownResult("NoDesiredState"), nil
	}
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("application/%s: get desired service: %w", s.name, err)
	}

	plan := s.plan(ctx, svc)
	groups := groupByNode(plan)
	stale := s.known(staleNodes(svc, plan))
	if s.deps.Pending != nil {
		for _, node := range s.deps.Pending() {
			if !slices.Contains(plan, node) && !slices.Contains(stale, node) && s.knownNode(node) {
				stale = append(stale, node)
			}
		}
	}
	s.remember(groups, stale)
	if s.deps.Begin != nil {
		s.deps.Begin(plan)
	}
	committed := committedPlacement(svc, len(plan))
	if s.deps.Track != nil {
		var trackErrs []error
		for _, g := range groups {
			if !slices.Contains(committed, g.node) {
				if terr := s.deps.Track(g.node); terr != nil {
					trackErrs = append(trackErrs, terr)
				}
			}
		}
		if len(trackErrs) > 0 {
			terr := errors.Join(trackErrs...)
			return notReady("SpreadTrackFailed", terr), fmt.Errorf("application/%s: store spread cleanup node: %w", s.name, terr)
		}
	}

	capture := &deployCapture{}
	var results []nodeResult
	var subs []SpreadSub
	var errs []error
	for _, g := range groups {
		indexes := g.indexes
		if len(groups) == 1 && len(indexes) == len(plan) {
			indexes = nil
		}
		sub := s.deps.Build(g.node, indexes, capture)
		subs = append(subs, sub)
		if k, ok := sub.(replicaKeeper); ok {
			if keep := keptIndexes(committed, g); len(keep) > 0 {
				k.KeepReplicas(keep)
			}
		}
		res, rerr := sub.Reconcile(ctx)
		results = append(results, nodeResult{node: g.node, res: res})
		if rerr != nil {
			errs = append(errs, rerr)
		}
	}
	for _, sub := range subs {
		if d, ok := sub.(hookDeferrer); ok && d.HookPending() {
			s.setHookOwed(true)
		}
	}
	agg := aggregateSpread(results)
	if !isReady(agg) {
		return agg, errors.Join(errs...)
	}

	// New nodes are proven, so ingress may now route to them and the old ones can drain.
	if want := committedNodes(svc, plan); !slices.Equal(want, svc.ReplicaNodes) && s.deps.Commit != nil {
		// The placement stops naming the dropped nodes at the commit, so their rows must exist first.
		if s.deps.Track != nil {
			for _, node := range s.known(staleNodes(svc, plan)) {
				if terr := s.deps.Track(node); terr != nil {
					return notReady("SpreadTrackFailed", terr), fmt.Errorf("application/%s: store spread cleanup node: %w", s.name, terr)
				}
			}
		}
		if cerr := s.deps.Commit(ctx, s.name, want); cerr != nil {
			return notReady("SpreadCommitFailed", cerr), fmt.Errorf("application/%s: commit replica nodes: %w", s.name, cerr)
		}
	}
	// Read only after the commit: a failed commit above must keep the hook owed for the next pass.
	owed := s.setHookOwed(false)
	for _, sub := range subs {
		if d, ok := sub.(hookDeferrer); ok && owed {
			d.OweHook()
		}
		if f, ok := sub.(spreadFinisher); ok {
			if ferr := f.FinishSpread(ctx); ferr != nil {
				errs = append(errs, ferr)
			}
		}
	}
	if s.deps.Untrack != nil {
		for _, g := range groups {
			s.deps.Untrack(g.node)
		}
	}
	for _, node := range stale {
		if _, cerr := s.deps.Build(node, []int{}, capture).Reconcile(ctx); cerr != nil {
			errs = append(errs, cerr)
		}
	}
	if capture.count() > 0 && s.deps.Recorder != nil {
		if rerr := s.deps.Recorder.RecordDeploy(ctx, s.name, time.Now()); rerr != nil {
			errs = append(errs, fmt.Errorf("record deploy metric: %w", rerr))
		}
	}
	if s.deps.NextRetry != nil {
		if wait := s.deps.NextRetry(); wait > 0 && (agg.RequeueAfter == 0 || wait < agg.RequeueAfter) {
			agg.RequeueAfter = wait
		}
	}
	return agg, errors.Join(errs...)
}

// Teardown removes the service from every node it was last seen on.
func (s *SpreadController) Teardown(ctx context.Context) error {
	// No node is serving a live replica any more, so no cleanup may be skipped as "active".
	if s.deps.Begin != nil {
		s.deps.Begin(nil)
	}
	s.mu.Lock()
	nodes := slices.Clone(s.lastNodes)
	s.mu.Unlock()
	var errs []error
	for _, node := range nodes {
		if err := s.deps.Build(node, []int{}, &deployCapture{}).Teardown(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// setHookOwed stores v and returns the previous value.
func (s *SpreadController) setHookOwed(v bool) bool {
	if s.deps.Hooks != nil {
		return s.deps.Hooks.set(s.name, v)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	prev := s.hookOwed
	s.hookOwed = v
	return prev
}

func (s *SpreadController) knownNode(node string) bool {
	return s.deps.KnownNode == nil || s.deps.KnownNode(node)
}

// known drops nodes whose row is gone: nothing can be built or cleaned there.
func (s *SpreadController) known(nodes []string) []string {
	return slices.DeleteFunc(nodes, func(n string) bool { return !s.knownNode(n) })
}

func (s *SpreadController) remember(groups []spreadGroup, stale []string) {
	var nodes []string
	for _, g := range groups {
		nodes = append(nodes, g.node)
	}
	nodes = append(nodes, stale...)
	s.mu.Lock()
	s.lastNodes = nodes
	s.mu.Unlock()
}

// plan returns the node of every replica index, falling back to the home node.
func (s *SpreadController) plan(ctx context.Context, svc *store.DesiredService) []string {
	replicas := max(svc.Replicas, store.DefaultReplicas)
	var nodes []string
	switch {
	case s.deps.Plan != nil:
		nodes, _ = s.deps.Plan(ctx, svc)
	case len(svc.ReplicaNodes) > 0:
		nodes = svc.ReplicaNodes
	}
	if len(nodes) != replicas {
		nodes = make([]string, replicas)
		for i := range nodes {
			nodes[i] = svc.NodeID
		}
	}
	return nodes
}

func groupByNode(plan []string) []spreadGroup {
	var groups []spreadGroup
	for i, node := range plan {
		at := slices.IndexFunc(groups, func(g spreadGroup) bool { return g.node == node })
		if at < 0 {
			groups = append(groups, spreadGroup{node: node})
			at = len(groups) - 1
		}
		groups[at].indexes = append(groups[at].indexes, i)
	}
	return groups
}

// committedPlacement is the node of each replica the store says is live now.
func committedPlacement(svc *store.DesiredService, replicas int) []string {
	out := make([]string, replicas)
	for i := range out {
		out[i] = svc.NodeID
	}
	// A changed replica count still leaves the committed replicas on their recorded nodes.
	copy(out, svc.ReplicaNodes)
	return out
}

// keptIndexes are replicas the committed placement still has on g's node that the new plan moves away.
func keptIndexes(committed []string, g spreadGroup) []int {
	var out []int
	for i, node := range committed {
		if node == g.node && !slices.Contains(g.indexes, i) {
			out = append(out, i)
		}
	}
	return out
}

// staleNodes lists nodes the committed placement used that have none in the new plan. A home node
// the placement already left is not listed: its cleanup row waits out the retry window.
func staleNodes(svc *store.DesiredService, plan []string) []string {
	var out []string
	for _, node := range committedPlacement(svc, max(len(plan), len(svc.ReplicaNodes))) {
		if !slices.Contains(plan, node) && !slices.Contains(out, node) {
			out = append(out, node)
		}
	}
	return out
}

// committedNodes is the ReplicaNodes value for plan: nil when everything sits on the home node.
func committedNodes(svc *store.DesiredService, plan []string) []string {
	if !slices.ContainsFunc(plan, func(n string) bool { return n != svc.NodeID }) {
		return nil
	}
	return plan
}

type nodeResult struct {
	node string
	res  reconcile.Result
}

func nodeLabel(node string) string {
	if node == "" {
		return "control plane"
	}
	return node
}

// aggregateSpread folds per-node results into one Ready condition: ready only when every node is.
func aggregateSpread(results []nodeResult) reconcile.Result {
	var out reconcile.Result
	reason := ""
	for _, nr := range results {
		if nr.res.RequeueAfter > 0 && (out.RequeueAfter == 0 || nr.res.RequeueAfter < out.RequeueAfter) {
			out.RequeueAfter, out.KeyOnly = nr.res.RequeueAfter, nr.res.KeyOnly
		}
		for _, c := range nr.res.Conditions {
			if c.Type != reconcile.ConditionTypeReady {
				out.Conditions = append(out.Conditions, c)
				continue
			}
			if c.Status != reconcile.ConditionTrue {
				first := reconcile.Condition{Type: c.Type, Status: c.Status, Reason: c.Reason, Message: nodeLabel(nr.node) + ": " + c.Message}
				if !hasNotReady(out) {
					out.Conditions = append([]reconcile.Condition{first}, out.Conditions...)
				}
				continue
			}
			if reason == "" || c.Reason == "Deployed" {
				reason = c.Reason
			}
		}
	}
	if !hasNotReady(out) {
		ready := reconcile.Condition{Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionTrue, Reason: reason}
		out.Conditions = append([]reconcile.Condition{ready}, out.Conditions...)
	}
	return out
}

func hasNotReady(r reconcile.Result) bool {
	for _, c := range r.Conditions {
		if c.Type == reconcile.ConditionTypeReady && c.Status != reconcile.ConditionTrue {
			return true
		}
	}
	return false
}
