package application

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/spec"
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
	// SetReplicas stores the node count of a per-node service as its replica count, so every sub
	// controller sees one index per node. Nil leaves the count alone.
	SetReplicas func(ctx context.Context, name string, replicas int) error
	// Build makes a node's controller: nil indexes means every replica, empty means cleanup only.
	// rec must be installed last so it wins over any real deploy recorder.
	Build func(node string, indexes []int, rec DeployRecorder) SpreadSub
	// Recorder receives one deploy record per rollout, however many nodes deployed.
	Recorder DeployRecorder
	// Rollouts receives one rollout state per pass from the aggregate; subs only capture theirs. Nil records nothing.
	Rollouts RolloutRecorder
	// InspectFailThreshold is the consecutive InspectFailed passes before a release is failed; nil or 0 never records.
	InspectFailThreshold func(ctx context.Context) int
	// Inspect keeps the inspect failure count across the per-pass rebuild. Nil keeps it on the wrapper.
	Inspect *SpreadInspectState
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
	// Cutover keeps an unproven release change across the per-pass rebuild. Nil keeps it on the wrapper.
	Cutover *SpreadCutoverState
	// NodeWait is how long a pass waits on one node before going on without it; nil or 0 waits forever.
	NodeWait func(ctx context.Context) time.Duration
	// Nodes keeps the calls still running across the per-pass rebuild. Nil keeps them on the wrapper.
	Nodes *SpreadNodeState
}

// SpreadHookState holds, per service, a post-deploy hook that deployed but still waits for a commit.
type SpreadHookState struct {
	mu   sync.Mutex
	owed map[string]bool
}

// NewSpreadHookState returns an empty state to share between passes.
func NewSpreadHookState() *SpreadHookState { return &SpreadHookState{owed: map[string]bool{}} }

// Retain forgets every service not in live, so a removed service cannot leak its owed hook to a
// later service with the same name.
func (h *SpreadHookState) Retain(live map[string]bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for name := range h.owed {
		if !live[name] {
			delete(h.owed, name)
		}
	}
}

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

// preDeployHolder reports a primary whose pre-deploy command has not finished, so no other node may
// start the release yet. Once it finished, an unready primary no longer stops the others from healing.
type preDeployHolder interface{ PreDeployPending() bool }

// replicaKeeper lets a sub spare replicas that the committed placement still puts on its node.
type replicaKeeper interface{ KeepReplicas(indexes []int) }

// homeExpecter lets a sub refuse to run once the service moved off the home this pass planned for.
type homeExpecter interface{ ExpectHome(nodeID string) }

// SpreadController runs one service as per-node sub controllers under a single status.
type SpreadController struct {
	name string
	deps SpreadDeps

	mu         sync.Mutex
	lastNodes  []string
	hookOwed   bool // a pass deployed but a node failed, so the hook still waits for the commit
	cutover    bool // a release change deployed on some node and is not yet proven on all of them
	ownInspect *inspectSlot
	ownNodes   *SpreadNodeState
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

// rolloutCapture stands in for the sub controllers' deploy and rollout recorders.
type rolloutCapture struct {
	deployCapture
	cmu       sync.Mutex
	states    []capturedRollout
	failures  []capturedFailure
	recovered bool
}

type capturedRollout struct{ image, state, imageID string }

type capturedFailure struct{ image, reason string }

// WithSpreadCapture installs a spread wrapper's capture as the deploy recorder and the only rollout
// recorder, so a sub never stamps history itself whatever option follows. Any other recorder only counts deploys.
func WithSpreadCapture(rec DeployRecorder) Option {
	return func(ctrl *Controller) {
		ctrl.deployRecorder = rec
		ctrl.capturing = true
		if rc, ok := rec.(*rolloutCapture); ok {
			ctrl.rollouts = rc
			return
		}
		ctrl.rollouts = nil
	}
}

func (r *rolloutCapture) RecordRollout(_ context.Context, _, image, state, running string) error {
	r.cmu.Lock()
	r.states = append(r.states, capturedRollout{image, state, running})
	r.cmu.Unlock()
	return nil
}

func (r *rolloutCapture) RecordRolloutFailure(_ context.Context, _, image, reason string) error {
	r.cmu.Lock()
	r.failures = append(r.failures, capturedFailure{image, reason})
	r.cmu.Unlock()
	return nil
}

func (r *rolloutCapture) RecoverRestartRollout(context.Context, string, string) error {
	r.cmu.Lock()
	r.recovered = true
	r.cmu.Unlock()
	return nil
}

// merge folds one node's finished capture into the pass capture.
func (r *rolloutCapture) merge(o *rolloutCapture) {
	o.cmu.Lock()
	states, failures, recovered := slices.Clone(o.states), slices.Clone(o.failures), o.recovered
	o.cmu.Unlock()
	n := o.count()
	r.mu.Lock()
	r.n += n
	r.mu.Unlock()
	r.cmu.Lock()
	defer r.cmu.Unlock()
	r.states = append(r.states, states...)
	r.failures = append(r.failures, failures...)
	r.recovered = r.recovered || recovered
}

// SpreadInspectState keeps the inspect failure count of each spread service across wrapper rebuilds.
type SpreadInspectState struct {
	mu    sync.Mutex
	slots map[string]*inspectSlot
}

type inspectSlot struct {
	mu sync.Mutex
	t  *inspectTrack
}

// NewSpreadInspectState returns an empty state to share between passes.
func NewSpreadInspectState() *SpreadInspectState {
	return &SpreadInspectState{slots: map[string]*inspectSlot{}}
}

// Retain drops the slots of services not in live.
func (h *SpreadInspectState) Retain(live map[string]bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for name := range h.slots {
		if !live[name] {
			delete(h.slots, name)
		}
	}
}

func (h *SpreadInspectState) slot(name string) *inspectSlot {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.slots[name] == nil {
		h.slots[name] = &inspectSlot{}
	}
	return h.slots[name]
}

// recordRollout writes the one rollout state of a pass, only for the image the service still wants:
// serving when every node is ready, a captured failure or non-serving state otherwise, and nothing
// for recoverable errors or while the pass is in progress. A desired change mid-pass skips the write.
func (s *SpreadController) recordRollout(ctx context.Context, svc *store.DesiredService, rc *rolloutCapture, agg reconcile.Result) {
	rr := s.deps.Rollouts
	if rr == nil {
		return
	}
	now, gerr := s.deps.Store.GetDesiredService(ctx, s.name)
	if errors.Is(gerr, store.ErrServiceNotFound) || (gerr == nil && now != nil && desiredChanged(svc, now)) {
		return
	}
	image := svc.Image
	rc.cmu.Lock()
	states, failures, recovered := slices.Clone(rc.states), slices.Clone(rc.failures), rc.recovered
	rc.cmu.Unlock()
	foreign := false
	states = slices.DeleteFunc(states, func(st capturedRollout) bool { foreign = foreign || st.image != image; return st.image != image })
	failures = slices.DeleteFunc(failures, func(f capturedFailure) bool { foreign = foreign || f.image != image; return f.image != image })
	ready := isReady(agg)
	var werr error
	switch {
	case ready && foreign:
	case ready:
		running := ""
		for _, st := range states {
			if st.state == store.RolloutStateServing {
				running = st.imageID
				break
			}
		}
		if recovered {
			if r, ok := rr.(restartRecoverer); ok {
				_ = r.RecoverRestartRollout(ctx, s.name, image)
			}
		}
		werr = rr.RecordRollout(ctx, s.name, image, store.RolloutStateServing, running)
		s.trackInspect(ctx, rr, image, running, agg)
	case len(failures) > 0:
		werr = rr.RecordRolloutFailure(ctx, s.name, image, failures[0].reason)
	default:
		if i := slices.IndexFunc(states, func(st capturedRollout) bool { return st.state != store.RolloutStateServing }); i >= 0 {
			werr = rr.RecordRollout(ctx, s.name, image, states[i].state, states[i].imageID)
		}
	}
	if !ready {
		s.trackInspect(ctx, rr, image, "", agg)
	}
	if werr != nil {
		slog.Warn("reconcile: spread rollout write failed", slog.String("service", s.name), slog.String("error", werr.Error()))
	}
}

// trackInspect thresholds InspectFailed on the aggregate like a plain app, so one blip never fails a release.
func (s *SpreadController) trackInspect(ctx context.Context, rr RolloutRecorder, image, serving string, agg reconcile.Result) {
	rec, ok := rr.(InspectFailureRecorder)
	if !ok {
		return
	}
	slot := s.inspectSlot()
	trackInspectFailure(ctx, rec, &slot.mu, &slot.t, s.deps.InspectFailThreshold, s.name, image, serving, agg)
}

func (s *SpreadController) inspectSlot() *inspectSlot {
	if s.deps.Inspect != nil {
		return s.deps.Inspect.slot(s.name)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ownInspect == nil {
		s.ownInspect = &inspectSlot{}
	}
	return s.ownInspect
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
	// Read once, before any cleanup row is written: a node busy now is left alone for the whole pass.
	busy := s.nodeState().busy(s.name)
	wait := s.nodeWait(ctx)
	remembered := slices.Clone(stale)
	for node := range busy {
		if !slices.Contains(plan, node) && !slices.Contains(remembered, node) {
			remembered = append(remembered, node)
		}
	}
	s.remember(groups, remembered)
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

	// A late answer is judged against what this pass started with, not a row that changed since.
	started := *svc
	capture := &rolloutCapture{}
	var results []nodeResult
	var subs []SpreadSub
	var errs []error
	var stuck []string
	// Without the cutover gate a node drops its old replicas by itself, so nodes stay strictly in turn.
	ordered := svc.Strategy == strategyRecreate || svc.HostPort != nil
	hold := ordered && slices.ContainsFunc(groups, func(g spreadGroup) bool { return busy[g.node] })
	for _, g := range groups {
		// Later nodes must not start a release before the primary ran its pre-deploy hook.
		blocks := ordered || (slices.Contains(g.indexes, 0) && svc.Hooks != nil && svc.Hooks.PreDeploy != "")
		if busy[g.node] {
			stuck = append(stuck, g.node)
			hold = hold || blocks
			continue
		}
		if hold {
			continue
		}
		indexes := g.indexes
		if len(groups) == 1 && len(indexes) == len(plan) {
			indexes = nil
		}
		own := &rolloutCapture{}
		sub := s.deps.Build(g.node, indexes, own)
		if k, ok := sub.(replicaKeeper); ok {
			if keep := keptIndexes(committed, g); len(keep) > 0 {
				k.KeepReplicas(keep)
			}
		}
		if h, ok := sub.(homeExpecter); ok {
			h.ExpectHome(svc.NodeID)
		}
		var res reconcile.Result
		var rerr error
		slow, perr := s.onNode(ctx, wait, g.node, func(c context.Context) error {
			res, rerr = sub.Reconcile(c)
			return nil
		}, func(c context.Context) { s.keepLate(c, &started, sub, own) })
		if slow {
			stuck = append(stuck, g.node)
			hold = hold || blocks
			continue
		}
		if p, ok := sub.(preDeployHolder); ok && p.PreDeployPending() {
			hold = true
		}
		capture.merge(own)
		subs = append(subs, sub)
		results = append(results, nodeResult{node: g.node, res: res})
		if err := errors.Join(rerr, perr); err != nil {
			errs = append(errs, err)
		}
	}
	for _, sub := range subs {
		if d, ok := sub.(hookDeferrer); ok && d.HookPending() {
			s.setHookOwed(true)
		}
	}
	// A move landed mid-pass: committing this plan would put the old home back.
	if now, gerr := s.deps.Store.GetDesiredService(ctx, s.name); gerr == nil && now != nil && now.NodeID != svc.NodeID {
		return reconcile.Result{}, nil
	}
	agg := aggregateSpread(results)
	if len(stuck) > 0 {
		agg = markStuck(agg, stuck, wait, len(errs) > 0)
		requeueSoon(&agg, wait)
		if capture.count() > 0 {
			s.nodeState().setDeployed(s.name, true)
		}
	}
	s.recordRollout(ctx, svc, capture, agg)
	armed := s.cutoverArmed()
	if capture.count() > 0 && !armed && s.armsCutover(ctx, subs) {
		armed = true
		s.setCutover(true)
	}
	if !isReady(agg) {
		// A failed node must not leave the proven ones serving the new release next to the old one.
		if armed && len(errs) > 0 {
			aborted, slow := s.abortCutover(ctx, wait, subs, results)
			errs = append(errs, aborted...)
			// An abort a node did not answer stays armed, so a later pass runs it again.
			if len(slow) == 0 {
				s.setCutover(false)
				s.nodeState().setDeployed(s.name, false)
			}
		}
		return agg, errors.Join(errs...)
	}
	deployed := capture.count() > 0 || s.nodeState().hasDeployed(s.name)
	if armed || deployed {
		for _, sub := range subs {
			if g, ok := sub.(cutoverHolder); ok {
				g.MarkCutover()
			}
		}
	}
	s.setCutover(false)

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
	var uncleaned []string
	for i, sub := range subs {
		if d, ok := sub.(hookDeferrer); ok && owed {
			d.OweHook()
		}
		if f, ok := sub.(spreadFinisher); ok {
			slow, ferr := s.onNode(ctx, wait, results[i].node, f.FinishSpread, nil)
			if slow {
				uncleaned = append(uncleaned, results[i].node)
			}
			if ferr != nil {
				errs = append(errs, ferr)
			}
		}
	}
	if s.deps.Untrack != nil {
		for _, g := range groups {
			s.deps.Untrack(g.node)
		}
	}
	// A stuck cleanup keeps its row: the row is dropped only when the node call succeeds.
	for _, node := range stale {
		if busy[node] {
			continue
		}
		sub := s.deps.Build(node, []int{}, &rolloutCapture{})
		var cerr error
		slow, perr := s.onNode(ctx, wait, node, func(c context.Context) error {
			_, cerr = sub.Reconcile(c)
			return nil
		}, nil)
		if slow {
			continue
		}
		if err := errors.Join(cerr, perr); err != nil {
			errs = append(errs, err)
		}
	}
	for node := range s.nodeState().busy(s.name) {
		if !slices.Contains(uncleaned, node) {
			uncleaned = append(uncleaned, node)
		}
	}
	s.nodeState().setDeployed(s.name, false)
	if deployed && s.deps.Recorder != nil {
		if rerr := s.deps.Recorder.RecordDeploy(ctx, s.name, time.Now()); rerr != nil {
			errs = append(errs, fmt.Errorf("record deploy metric: %w", rerr))
		}
	}
	if s.deps.NextRetry != nil {
		if wait := s.deps.NextRetry(); wait > 0 && (agg.RequeueAfter == 0 || wait < agg.RequeueAfter) {
			agg.RequeueAfter = wait
		}
	}
	if len(uncleaned) > 0 {
		agg = markCleanupStuck(agg, uncleaned, wait)
		requeueSoon(&agg, wait)
	}
	return agg, errors.Join(errs...)
}

// recordLateFailure keeps a failure that answered after its pass, or the attempt stays "succeeded".
func (s *SpreadController) recordLateFailure(ctx context.Context, svc *store.DesiredService, own *rolloutCapture) {
	if s.deps.Rollouts == nil || ctx.Err() != nil {
		return
	}
	own.cmu.Lock()
	failures := slices.Clone(own.failures)
	own.cmu.Unlock()
	i := slices.IndexFunc(failures, func(f capturedFailure) bool { return f.image == svc.Image })
	if i < 0 {
		return
	}
	now, err := s.deps.Store.GetDesiredService(ctx, s.name)
	if err != nil || now == nil || desiredChanged(svc, now) {
		return
	}
	if err := s.deps.Rollouts.RecordRolloutFailure(ctx, s.name, svc.Image, failures[i].reason); err != nil {
		slog.Warn("reconcile: late spread rollout failure write failed", slog.String("service", s.name), slog.String("error", err.Error()))
	}
}

// keepLate saves what a call that outlived its pass owes: a failure, the deploy record, the hook and the cutover.
func (s *SpreadController) keepLate(ctx context.Context, svc *store.DesiredService, sub SpreadSub, own *rolloutCapture) {
	s.recordLateFailure(ctx, svc, own)
	if d, ok := sub.(hookDeferrer); ok && d.HookPending() {
		s.setHookOwed(true)
	}
	if own.count() == 0 {
		return
	}
	s.nodeState().setDeployed(s.name, true)
	if g, ok := sub.(cutoverHolder); ok && g.CutoverPending(ctx) {
		s.setCutover(true)
	}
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

func (s *SpreadController) cutoverArmed() bool {
	if s.deps.Cutover != nil {
		return s.deps.Cutover.get(s.name)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cutover
}

func (s *SpreadController) setCutover(v bool) {
	if s.deps.Cutover != nil {
		s.deps.Cutover.set(s.name, v)
		return
	}
	s.mu.Lock()
	s.cutover = v
	s.mu.Unlock()
}

// armsCutover reports whether a node deployed the new release while the old one still runs there or elsewhere.
func (s *SpreadController) armsCutover(ctx context.Context, subs []SpreadSub) bool {
	for _, sub := range subs {
		if g, ok := sub.(cutoverHolder); ok && g.CutoverPending(ctx) {
			return true
		}
	}
	return false
}

// abortCutover removes the new replicas on nodes that were ready, so the old release alone keeps
// serving. slow lists the nodes that did not answer.
func (s *SpreadController) abortCutover(ctx context.Context, wait time.Duration, subs []SpreadSub, results []nodeResult) (errs []error, slow []string) {
	for i, sub := range subs {
		g, ok := sub.(cutoverHolder)
		if !ok || !isReady(results[i].res) {
			continue
		}
		stuck, err := s.onNode(ctx, wait, results[i].node, g.AbortCutover, nil)
		if stuck {
			slow = append(slow, results[i].node)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("application/%s: abort cutover on %s: %w", s.name, nodeLabel(results[i].node), err))
		}
	}
	return errs, slow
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
	if svc.Workload == spec.WorkloadPerNode {
		if nodes := s.perNodePlan(ctx, svc); nodes != nil {
			return nodes
		}
	}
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

// perNodePlan returns one node per replica for a per-node service and makes the stored replica count
// match. An empty plan keeps the committed nodes, so a failed node read never evicts every replica.
// Nil means the plan could not be applied and the plain fallback decides.
func (s *SpreadController) perNodePlan(ctx context.Context, svc *store.DesiredService) []string {
	var nodes []string
	if s.deps.Plan != nil {
		nodes, _ = s.deps.Plan(ctx, svc)
	}
	if len(nodes) == 0 {
		nodes = slices.Clone(svc.ReplicaNodes)
	}
	if len(nodes) == 0 {
		return nil
	}
	if svc.Replicas != len(nodes) {
		if s.deps.SetReplicas == nil {
			return nil
		}
		if err := s.deps.SetReplicas(ctx, s.name, len(nodes)); err != nil {
			slog.Warn("reconcile: per-node replica count not stored", slog.String("service", s.name), slog.String("error", err.Error()))
			return nil
		}
		svc.Replicas = len(nodes)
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
