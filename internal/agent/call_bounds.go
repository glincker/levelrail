package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/agent/agentpb"
	"github.com/glincker/levelrail/internal/docker"
)

// Env seeds for the bounds on one unary call to a node; the live values come
// from the runtime settings once SetCallBoundsSource is wired.
const (
	EnvReadTimeout   = "APP_AGENT_READ_TIMEOUT"
	EnvCallTimeout   = "APP_AGENT_CALL_TIMEOUT"
	EnvSlowRetry     = "APP_AGENT_SLOW_RETRY"
	EnvSlowTripAfter = "APP_AGENT_SLOW_TRIP_AFTER"

	defaultReadTimeout   = 20 * time.Second
	defaultCallTimeout   = 15 * time.Minute
	defaultSlowRetry     = 30 * time.Second
	defaultSlowTripAfter = 3
)

// ErrNodeSlow is returned for reads on a node that stopped answering them in time.
var ErrNodeSlow = docker.ErrNodeSlow

// CallBounds is how long one call to a node may take, and when a node counts as slow.
type CallBounds struct {
	Read      time.Duration
	Call      time.Duration
	SlowRetry time.Duration
	TripAfter int
}

var boundsSource atomic.Pointer[func() CallBounds]

// SetCallBoundsSource makes every call re-read its bounds, so the settings apply live.
func SetCallBoundsSource(f func() CallBounds) {
	if f == nil {
		boundsSource.Store(nil)
		return
	}
	boundsSource.Store(&f)
}

func envDuration(key string, fallback time.Duration) time.Duration {
	// ref: 8ae450ef7236
	if d, err := time.ParseDuration(os.Getenv(key)); err == nil && d > 0 {
		return d
	}
	return fallback
}

// currentBounds fills any unset value from env, then the default, so a zero
// from a missing setting never turns a bound off.
func currentBounds() CallBounds {
	var b CallBounds
	if f := boundsSource.Load(); f != nil {
		b = (*f)()
	}
	if b.Read <= 0 {
		b.Read = envDuration(EnvReadTimeout, defaultReadTimeout)
	}
	if b.Call <= 0 {
		b.Call = envDuration(EnvCallTimeout, defaultCallTimeout)
	}
	if b.SlowRetry <= 0 {
		b.SlowRetry = envDuration(EnvSlowRetry, defaultSlowRetry)
	}
	if b.TripAfter <= 0 {
		b.TripAfter = defaultSlowTripAfter
		if n, err := strconv.Atoi(os.Getenv(EnvSlowTripAfter)); err == nil && n > 0 {
			b.TripAfter = n
		}
	}
	return b
}

// quickRead reports whether req is a lookup a healthy node answers at once.
// Stats is left out: it samples over time and a busy engine answers it late.
func quickRead(req *agentpb.AgentRequest) bool {
	switch req.GetOp().(type) {
	case *agentpb.AgentRequest_InspectByName, *agentpb.AgentRequest_InspectExitState,
		*agentpb.AgentRequest_InspectContainers, *agentpb.AgentRequest_ListByPrefix,
		*agentpb.AgentRequest_ListNetworksByPrefix, *agentpb.AgentRequest_ContainerNetworks:
		return true
	}
	return false
}

// bulkTransfer reports whether req moves image or build data, which can
// saturate the session and delay lookups on a node that is otherwise fine.
func bulkTransfer(req *agentpb.AgentRequest) bool {
	switch req.GetOp().(type) {
	case *agentpb.AgentRequest_PullImage, *agentpb.AgentRequest_Build:
		return true
	}
	return false
}

// slowState remembers timed out reads, so a serial loop pays the timeout a
// few times and not once per resource.
type slowState struct {
	mu      sync.Mutex
	misses  int
	since   time.Time
	retryAt time.Time
	probing bool
	bulk    atomic.Int32
}

// admit lets one probe through per retry window while the node is slow, and
// never a second one while the first still waits on the node.
func (s *slowState) admit(now time.Time, retry time.Duration) (ok, probe bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.since.IsZero() {
		return true, false
	}
	if s.probing || now.Before(s.retryAt) {
		return false, false
	}
	s.retryAt, s.probing = now.Add(retry), true
	return true, true
}

func (s *slowState) endProbe() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.probing = false
}

// miss counts one timed out read and trips after tripAfter in a row. A read
// that timed out behind a bulk transfer says nothing about the node.
func (s *slowState) miss(now time.Time, retry time.Duration, tripAfter int, duringBulk bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.since.IsZero() {
		s.retryAt = now.Add(retry)
		return
	}
	if duringBulk || s.bulk.Load() > 0 {
		return
	}
	s.misses++
	if s.misses >= tripAfter {
		s.since, s.retryAt = now, now.Add(retry)
	}
}

func (s *slowState) clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.misses, s.since, s.retryAt = 0, time.Time{}, time.Time{}
}

func (s *slowState) slowSince() (time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.since, !s.since.IsZero()
}

// Call sends req and waits for its response, never longer than the bound for its kind.
func (m *mux) Call(ctx context.Context, req *agentpb.AgentRequest) (*agentpb.AgentResponse, error) {
	id, err := randomRequestID()
	if err != nil {
		return nil, err
	}
	b := currentBounds()
	if !quickRead(req) {
		// A caller with its own deadline (a build, a large pull) knows better than the fallback.
		if _, ok := ctx.Deadline(); !ok {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, b.Call)
			defer cancel()
		}
		return m.CallWithID(ctx, id, req)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ok, probe := m.slow.admit(time.Now(), b.SlowRetry)
	if !ok {
		return nil, ErrNodeSlow
	}
	if probe {
		defer m.slow.endProbe()
	}
	duringBulk := m.slow.bulk.Load() > 0
	bounded, cancel := context.WithTimeout(ctx, b.Read)
	defer cancel()
	resp, err := m.CallWithID(bounded, id, req)
	switch {
	case ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded):
		m.slow.miss(time.Now(), b.SlowRetry, b.TripAfter, duringBulk)
		return nil, fmt.Errorf("%w after %s: %w", ErrNodeSlow, b.Read, err)
	case err == nil:
		m.slow.clear()
	}
	return resp, err
}

// SlowSince reports when this node's reads started timing out, false while it answers.
func (t *GRPCTransport) SlowSince() (time.Time, bool) { return t.mux.slow.slowSince() }
