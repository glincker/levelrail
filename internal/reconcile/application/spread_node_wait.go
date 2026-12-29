package application

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

// Ready reasons for a spread service with a node that stopped answering.
const (
	reasonNodeStuck        = "NodeStuck"
	reasonNodeCleanupStuck = "NodeCleanupStuck"
)

// SpreadNodeState tracks every running node call of a spread app. It is shared across the
// per-pass rebuild, so one node group never has two calls and stale calls can be cancelled.
type SpreadNodeState struct {
	base context.Context

	mu       sync.Mutex
	running  map[string]map[string]*spreadCall // service, then node
	deployed map[string]bool                   // a deploy not yet recorded because a node was stuck
	latest   map[string]store.DesiredService   // desired state as last observed
	held     map[string]int                    // services being torn down, no new calls
	closed   bool
}

type spreadCall struct {
	cancel   context.CancelFunc
	done     chan struct{}
	desired  string // fingerprint the call works for, empty when never observed
	detached bool
	stale    bool
	shielded bool // a pre-deploy command is running, see shieldSpreadCall
}

// NewSpreadNodeState returns an empty state; ending base cancels every call still running.
func NewSpreadNodeState(base context.Context) *SpreadNodeState {
	// ref: 8b15827b045b
	return &SpreadNodeState{base: base, running: map[string]map[string]*spreadCall{}, deployed: map[string]bool{}, held: map[string]int{}}
}

// desiredPrint ignores ReplicaNodes, which the spread commit writes itself.
func desiredPrint(svc store.DesiredService) string {
	svc.ReplicaNodes = nil
	b, err := json.Marshal(svc)
	if err != nil {
		return ""
	}
	return string(b)
}

// Observe takes the current desired services. A call whose app is gone, stopped or changed is
// stale: it is cancelled once no pass is waiting on it, so it cannot undo the newer state.
func (h *SpreadNodeState) Observe(services []store.DesiredService) {
	latest := make(map[string]store.DesiredService, len(services))
	for _, svc := range services {
		latest[svc.Name] = svc
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.latest = latest
	for name := range h.deployed {
		if _, ok := latest[name]; !ok {
			delete(h.deployed, name)
		}
	}
	for name, calls := range h.running {
		svc, ok := latest[name]
		current := ""
		if ok {
			current = desiredPrint(svc)
		}
		for _, c := range calls {
			if !ok || (c.desired != "" && c.desired != current) {
				c.stale = true
			}
			// Only a deleted app cuts a running pre-deploy command, which may be a migration.
			if c.stale && c.detached && (!ok || !c.shielded) {
				c.cancel()
			}
		}
	}
}

type spreadShieldKey struct{}

type spreadShield struct {
	state *SpreadNodeState
	call  *spreadCall
}

// shieldSpreadCall keeps the node call around ctx from being cancelled as stale until the returned
// func runs. Teardown and shutdown still cancel it.
func shieldSpreadCall(ctx context.Context) func() {
	s, ok := ctx.Value(spreadShieldKey{}).(spreadShield)
	if !ok {
		return func() {}
	}
	set := func(on bool) {
		s.state.mu.Lock()
		defer s.state.mu.Unlock()
		s.call.shielded = on
		if !on && s.call.stale && s.call.detached {
			s.call.cancel()
		}
	}
	set(true)
	return func() { set(false) }
}

// Hold cancels every call of service, waits for them to return and refuses new ones until
// release. An error means a call is still running, so nothing may be reported removed.
func (h *SpreadNodeState) Hold(ctx context.Context, service string) (release func(), err error) {
	h.mu.Lock()
	h.held[service]++
	h.mu.Unlock()
	release = func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.held[service]--; h.held[service] <= 0 {
			delete(h.held, service)
		}
	}
	for {
		h.mu.Lock()
		var wait chan struct{}
		for _, c := range h.running[service] {
			c.stale = true
			c.cancel()
			wait = c.done
		}
		h.mu.Unlock()
		if wait == nil {
			return release, nil
		}
		select {
		case <-wait:
		case <-ctx.Done():
			release()
			return func() {}, fmt.Errorf("application/%s: a node call is still running, retry later: %w", service, ctx.Err())
		}
	}
}

// Close cancels every call, refuses new ones and waits until all returned or ctx ends.
func (h *SpreadNodeState) Close(ctx context.Context) bool {
	h.mu.Lock()
	h.closed = true
	var waits []chan struct{}
	for _, calls := range h.running {
		for _, c := range calls {
			c.stale = true
			c.cancel()
			waits = append(waits, c.done)
		}
	}
	h.mu.Unlock()
	for _, w := range waits {
		select {
		case <-w:
		case <-ctx.Done():
			return false
		}
	}
	return true
}

// start registers a call; nil means the node is busy or the app takes no new calls.
func (h *SpreadNodeState) start(service, node string, cancel context.CancelFunc) *spreadCall {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || h.held[service] > 0 || h.running[service][node] != nil {
		return nil
	}
	if h.running[service] == nil {
		h.running[service] = map[string]*spreadCall{}
	}
	c := &spreadCall{cancel: cancel, done: make(chan struct{})}
	if svc, ok := h.latest[service]; ok {
		c.desired = desiredPrint(svc)
	}
	h.running[service][node] = c
	return c
}

func (h *SpreadNodeState) finish(service, node string, c *spreadCall) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.running[service], node)
	if len(h.running[service]) == 0 {
		delete(h.running, service)
	}
	close(c.done)
}

// detach marks a call as no longer awaited by its pass.
func (h *SpreadNodeState) detach(c *spreadCall) {
	h.mu.Lock()
	defer h.mu.Unlock()
	c.detached = true
	if c.stale && !c.shielded {
		c.cancel()
	}
}

func (h *SpreadNodeState) stale(c *spreadCall) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return c.stale
}

func (h *SpreadNodeState) busy(service string) map[string]bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := map[string]bool{}
	for node := range h.running[service] {
		out[node] = true
	}
	return out
}

func (h *SpreadNodeState) setDeployed(service string, v bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if v {
		h.deployed[service] = true
		return
	}
	delete(h.deployed, service)
}

func (h *SpreadNodeState) hasDeployed(service string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.deployed[service]
}

// WithSpreadNodes makes Teardown cancel and wait out this app's running spread calls first.
// Never set it on a spread node controller: it would wait on itself.
func WithSpreadNodes(h *SpreadNodeState) Option {
	return func(c *Controller) { c.spreadNodes = h }
}

func (s *SpreadController) nodeState() *SpreadNodeState {
	if s.deps.Nodes != nil {
		return s.deps.Nodes
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ownNodes == nil {
		s.ownNodes = NewSpreadNodeState(context.Background())
	}
	return s.ownNodes
}

func (s *SpreadController) nodeWait(ctx context.Context) time.Duration {
	if s.deps.NodeWait == nil {
		return 0
	}
	return s.deps.NodeWait(ctx)
}

// onNode runs fn and stops waiting after wait (0 waits forever). The call is left running so a
// slow pull is not redone; late runs once it returns, unless it went stale. stuck means fn's
// results must not be read.
func (s *SpreadController) onNode(ctx context.Context, wait time.Duration, node string, fn func(context.Context) error, late func(context.Context)) (stuck bool, err error) {
	state := s.nodeState()
	runCtx := context.WithoutCancel(ctx)
	cancelDeadline := context.CancelFunc(func() {})
	if dl, ok := ctx.Deadline(); ok {
		// Extendable like the pass itself, for a pre-deploy command that needs longer.
		runCtx, cancelDeadline = reconcile.NewRunContext(runCtx, time.Until(dl))
	}
	runCtx, cancel := context.WithCancel(runCtx)
	call := state.start(s.name, node, cancel)
	if call == nil {
		cancel()
		cancelDeadline()
		return true, nil
	}
	runCtx = context.WithValue(runCtx, spreadShieldKey{}, spreadShield{state: state, call: call})
	stop := context.AfterFunc(state.base, cancel)

	var mu sync.Mutex
	detached := false
	done := make(chan error, 1)
	go func() {
		defer func() {
			stop()
			cancel()
			cancelDeadline()
		}()
		ferr := func() (ferr error) {
			// The engine's panic guard does not reach this goroutine.
			defer func() {
				if p := recover(); p != nil {
					ferr = fmt.Errorf("application/%s: panic on %s: %v", s.name, nodeLabel(node), p)
				}
			}()
			return fn(runCtx)
		}()
		mu.Lock()
		if !detached {
			state.finish(s.name, node, call)
			done <- ferr
			mu.Unlock()
			return
		}
		mu.Unlock()
		defer state.finish(s.name, node, call)
		if ferr != nil {
			slog.Warn("reconcile: late spread node call failed", slog.String("service", s.name), slog.String("node_id", node), slog.String("error", ferr.Error()))
		}
		if late != nil && !state.stale(call) {
			late(runCtx)
		}
	}()

	var expired <-chan time.Time
	if wait > 0 {
		timer := time.NewTimer(wait)
		defer timer.Stop()
		expired = timer.C
	}
	select {
	case err = <-done:
		return false, err
	case <-ctx.Done():
		cancel()
		return false, <-done
	case <-expired:
	}
	mu.Lock()
	defer mu.Unlock()
	select {
	case err = <-done:
		return false, err
	default:
		detached = true
		state.detach(call)
		slog.Warn("reconcile: spread node not answering, going on without it", slog.String("service", s.name), slog.String("node_id", node), slog.Duration("waited", wait))
		return true, nil
	}
}

func nodeList(nodes []string) string {
	labels := make([]string, 0, len(nodes))
	for _, n := range nodes {
		labels = append(labels, nodeLabel(n))
	}
	slices.Sort(labels)
	return strings.Join(slices.Compact(labels), ", ")
}

// markStuck makes the Ready condition name the stuck nodes; a real failure elsewhere keeps its reason.
func markStuck(agg reconcile.Result, nodes []string, wait time.Duration, failed bool) reconcile.Result {
	msg := fmt.Sprintf("%s: no answer after %s, its replicas are not updated yet", nodeList(nodes), wait)
	for i, c := range agg.Conditions {
		if c.Type != reconcile.ConditionTypeReady {
			continue
		}
		if failed && c.Status != reconcile.ConditionTrue {
			agg.Conditions[i].Message = c.Message + "; " + msg
			return agg
		}
		agg.Conditions[i] = reconcile.Condition{Type: c.Type, Status: reconcile.ConditionFalse, Reason: reasonNodeStuck, Message: msg}
		return agg
	}
	return agg
}

// markCleanupStuck keeps a ready service ready but says which node still holds old replicas.
func markCleanupStuck(agg reconcile.Result, nodes []string, wait time.Duration) reconcile.Result {
	for i, c := range agg.Conditions {
		if c.Type == reconcile.ConditionTypeReady && c.Status == reconcile.ConditionTrue {
			agg.Conditions[i].Reason = reasonNodeCleanupStuck
			agg.Conditions[i].Message = fmt.Sprintf("%s: no answer after %s, old replicas are not cleaned up yet", nodeList(nodes), wait)
		}
	}
	return agg
}

// requeueSoon re-runs only this service so a returned node is picked up without a resync.
func requeueSoon(agg *reconcile.Result, wait time.Duration) {
	if agg.RequeueAfter == 0 || wait < agg.RequeueAfter {
		agg.RequeueAfter, agg.KeyOnly = wait, true
	}
}
