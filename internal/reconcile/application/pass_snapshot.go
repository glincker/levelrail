package application

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

// EnvSnapshotMaxAge bounds how stale a shared container listing may get inside
// one pass, so a long deploy cannot leave later apps reading an old listing.
const EnvSnapshotMaxAge = "APP_RECONCILE_SNAPSHOT_MAX_AGE"

const defaultSnapshotMaxAge = 10 * time.Second

// EnvStopGrace sets how long a container gets to exit before Docker kills it.
const EnvStopGrace = "APP_RECONCILE_STOP_GRACE"

const defaultStopGrace = 10 * time.Second

// StopGraceFromEnv reads EnvStopGrace. Unset keeps the default; an invalid or
// non-positive value falls back to it with a warning.
func StopGraceFromEnv(getenv func(string) string) time.Duration {
	if getenv == nil {
		getenv = os.Getenv
	}
	raw := getenv(EnvStopGrace)
	if raw == "" {
		return defaultStopGrace
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		slog.Warn("reconcile: invalid stop grace, using default", slog.String("env", EnvStopGrace), slog.String("value", raw), slog.String("default", defaultStopGrace.String()))
		return defaultStopGrace
	}
	return d
}

// WithStopGrace sets the stop grace for old containers; d <= 0 keeps the default.
func WithStopGrace(d time.Duration) Option {
	return func(ctrl *Controller) { ctrl.stopGrace = d }
}

// SnapshotMaxAgeFromEnv reads EnvSnapshotMaxAge.
func SnapshotMaxAgeFromEnv(getenv func(string) string) time.Duration {
	if getenv == nil {
		getenv = os.Getenv
	}
	if d, err := time.ParseDuration(getenv(EnvSnapshotMaxAge)); err == nil && d > 0 {
		return d
	}
	return defaultSnapshotMaxAge
}

type nodeListing struct {
	at    time.Time
	epoch uint64
	all   []docker.ContainerState
}

type nodeInspect struct {
	at    time.Time
	epoch uint64
	set   *docker.InspectSet
}

// SnapshotNodes is the per node state that outlives one pass. Lanes let a run
// from one pass change a node while the next pass already holds its own
// snapshot, so the change count must be shared to keep that snapshot honest.
type SnapshotNodes struct {
	epochs      sync.Map // node -> *atomic.Uint64
	prefetching sync.Map // node -> struct{}
}

// NewSnapshotNodes builds the shared per node state for every pass snapshot.
func NewSnapshotNodes() *SnapshotNodes { return &SnapshotNodes{} }

func (n *SnapshotNodes) counter(node string) *atomic.Uint64 {
	if v, ok := n.epochs.Load(node); ok {
		return v.(*atomic.Uint64) //nolint:forcetypeassert // only counters are stored
	}
	v, _ := n.epochs.LoadOrStore(node, new(atomic.Uint64))
	return v.(*atomic.Uint64) //nolint:forcetypeassert // only counters are stored
}

func (n *SnapshotNodes) epoch(node string) uint64 { return n.counter(node).Load() }

func (n *SnapshotNodes) bump(node string) { n.counter(node).Add(1) }

// PassSnapshot shares one container listing per node across a single pass.
// Build a fresh one per pass so nothing outlives it and reconciling stays
// level-triggered; a controller that changes containers invalidates it.
type PassSnapshot struct {
	maxAge time.Duration
	now    func() time.Time
	shared *SnapshotNodes

	mu        sync.Mutex
	nodes     map[string]*nodeListing
	inspected map[string]*nodeInspect
	fetching  map[string]*listFetch
	calls     int
}

// listFetch is one in-flight listing that concurrent callers for a node share.
type listFetch struct {
	done  chan struct{}
	epoch uint64
	all   []docker.ContainerState
	err   error
}

// NewPassSnapshot builds an empty snapshot; maxAge <= 0 means the default.
func NewPassSnapshot(maxAge time.Duration) *PassSnapshot {
	if maxAge <= 0 {
		maxAge = defaultSnapshotMaxAge
	}
	return &PassSnapshot{maxAge: maxAge, now: time.Now, shared: NewSnapshotNodes(), nodes: map[string]*nodeListing{},
		inspected: map[string]*nodeInspect{}, fetching: map[string]*listFetch{}}
}

// ShareNodes makes s count container changes in shared, so changes made
// through other passes' snapshots invalidate it too. Call it before first use.
func (s *PassSnapshot) ShareNodes(shared *SnapshotNodes) *PassSnapshot {
	if shared != nil {
		s.shared = shared
	}
	return s
}

// Lists reports how many real listings the snapshot has issued.
func (s *PassSnapshot) Lists() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

// ListByPrefix answers a prefix query for node from the shared listing,
// fetching it from rt when it is missing, stale or invalidated.
func (s *PassSnapshot) ListByPrefix(ctx context.Context, node string, rt docker.Runtime, prefix string) ([]docker.ContainerState, error) {
	all, err := s.listing(ctx, node, rt)
	if err != nil {
		return nil, err
	}
	var out []docker.ContainerState
	for _, cs := range all {
		if strings.HasPrefix(cs.Name, prefix) {
			out = append(out, cs)
		}
	}
	return out, nil
}

// listing fetches outside the lock, so a slow node never blocks lookups on
// other nodes, and callers for the same node share one fetch.
func (s *PassSnapshot) listing(ctx context.Context, node string, rt docker.Runtime) ([]docker.ContainerState, error) {
	for {
		s.mu.Lock()
		epoch := s.shared.epoch(node)
		if l := s.nodes[node]; l != nil && l.epoch == epoch && s.now().Sub(l.at) <= s.maxAge {
			s.mu.Unlock()
			return l.all, nil
		}
		if f := s.fetching[node]; f != nil && f.epoch == epoch {
			s.mu.Unlock()
			select {
			case <-f.done:
			case <-ctx.Done():
				return nil, fmt.Errorf("list containers on %q: %w", node, ctx.Err())
			}
			// The leader's own deadline says nothing about this caller's, so try again.
			if isContextErr(f.err) && ctx.Err() == nil {
				continue
			}
			return f.all, f.err
		}
		f := &listFetch{done: make(chan struct{}), epoch: epoch}
		s.fetching[node] = f
		// Stamped at the start: the listing is only as fresh as the moment it was asked for.
		started := s.now()
		s.mu.Unlock()
		return s.fetch(ctx, node, rt, f, started)
	}
}

func (s *PassSnapshot) fetch(ctx context.Context, node string, rt docker.Runtime, f *listFetch, started time.Time) (all []docker.ContainerState, err error) {
	finished := false
	// Followers must never wait forever, even when the runtime panics.
	defer func() {
		if !finished {
			all, err = nil, fmt.Errorf("list containers on %q: listing aborted", node)
		}
		s.mu.Lock()
		if s.fetching[node] == f {
			delete(s.fetching, node)
		}
		if err == nil {
			s.calls++
			// A change on node during the fetch makes this listing stale for later callers.
			if s.shared.epoch(node) == f.epoch {
				s.nodes[node] = &nodeListing{at: started, epoch: f.epoch, all: all}
			}
		}
		s.mu.Unlock()
		f.all, f.err = all, err
		close(f.done)
	}()
	all, err = rt.ListByPrefix(ctx, "")
	if err != nil {
		err = fmt.Errorf("list containers on %q: %w", node, err)
	}
	finished = true
	return all, err
}

func isContextErr(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// Prefetch reads the states of names on node in one call, so the controllers
// of the pass answer their own container lookups from it. A runtime that
// cannot batch simply leaves every lookup to the runtime. A node whose
// previous prefetch still runs is skipped, so a hung node never piles them up.
func (s *PassSnapshot) Prefetch(ctx context.Context, node string, rt docker.Runtime, names []string) {
	if _, running := s.shared.prefetching.LoadOrStore(node, struct{}{}); running {
		return
	}
	defer s.shared.prefetching.Delete(node)
	s.mu.Lock()
	epoch := s.shared.epoch(node)
	started := s.now()
	s.mu.Unlock()
	set := docker.FetchInspectSet(ctx, rt, names)
	if set == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	// A late prefetch must not cover a container a controller changed meanwhile.
	if s.shared.epoch(node) == epoch {
		s.inspected[node] = &nodeInspect{at: started, epoch: epoch, set: set}
	}
}

// Inspect is rt.InspectByName answered from the prefetched states while they
// are fresh and no container on node has changed since.
func (s *PassSnapshot) Inspect(ctx context.Context, node string, rt docker.Runtime, name string) (*docker.ContainerState, error) {
	s.mu.Lock()
	n := s.inspected[node]
	if n != nil && (s.now().Sub(n.at) > s.maxAge || n.epoch != s.shared.epoch(node)) {
		delete(s.inspected, node)
		n = nil
	}
	var set *docker.InspectSet
	if n != nil {
		set = n.set
	}
	s.mu.Unlock()
	if state, covered := set.Lookup(name); covered {
		return state, nil
	}
	return rt.InspectByName(ctx, name)
}

// Invalidate drops node's cached views after a container there was created,
// started, stopped or removed.
func (s *PassSnapshot) Invalidate(node string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.nodes, node)
	delete(s.inspected, node)
	delete(s.fetching, node)
	s.shared.bump(node)
}

// WithPassSnapshot makes the controller list containers through snap, keyed by
// the node its runtime talks to.
func WithPassSnapshot(snap *PassSnapshot, node string) Option {
	return func(c *Controller) { c.snap, c.snapNode = snap, node }
}

// listPrefix lists containers named with prefix, from the pass snapshot when one is attached.
func (c *Controller) listPrefix(ctx context.Context, prefix string) ([]docker.ContainerState, error) {
	if c.snap == nil {
		return c.runtime.ListByPrefix(ctx, prefix)
	}
	return c.snap.ListByPrefix(ctx, c.snapNode, c.runtime, prefix)
}

// inspectByName is the runtime's InspectByName, from the pass snapshot's batch when it covers name.
func (c *Controller) inspectByName(ctx context.Context, name string) (*docker.ContainerState, error) {
	if c.snap == nil {
		return c.runtime.InspectByName(ctx, name)
	}
	return c.snap.Inspect(ctx, c.snapNode, c.runtime, name)
}

func (c *Controller) invalidateSnapshot() {
	if c.snap != nil {
		c.snap.Invalidate(c.snapNode)
	}
}

func (c *Controller) createContainer(ctx context.Context, spec docker.ContainerSpec) (string, error) {
	defer c.invalidateSnapshot()
	return c.runtime.Create(ctx, spec)
}

func (c *Controller) startContainer(ctx context.Context, id string) error {
	defer c.invalidateSnapshot()
	return c.runtime.Start(ctx, id)
}

func (c *Controller) stopContainer(ctx context.Context, id string) error {
	defer c.invalidateSnapshot()
	grace := c.stopGrace
	if grace <= 0 {
		grace = defaultStopGrace
	}
	// A container that is already gone is stopped; a delete must not fail on it.
	if err := c.runtime.Stop(ctx, id, grace); err != nil && !docker.IsNoSuchContainer(err) {
		return err
	}
	return nil
}

func (c *Controller) removeContainer(ctx context.Context, id string) error {
	defer c.invalidateSnapshot()
	remove := c.runtime.Remove
	// Anonymous volumes of a removed container are unreachable by its replacement, so they only leak disk.
	if vr, ok := c.runtime.(docker.AnonVolumeRemover); ok && c.removeAnonVolumes != nil && c.removeAnonVolumes(ctx) {
		remove = vr.RemoveWithVolumes
	}
	if err := remove(ctx, id, true); err != nil && !docker.IsNoSuchContainer(err) {
		return err
	}
	c.forgetPreDeployRun(ctx, id)
	c.forgetReleased(ctx, id)
	return nil
}

// WithRemoveAnonymousVolumes wires deploy.remove_anonymous_volumes; unset keeps them.
func WithRemoveAnonymousVolumes(on func(context.Context) bool) Option {
	return func(ctrl *Controller) { ctrl.removeAnonVolumes = on }
}

type imageIDEntry struct {
	id string
	at time.Time
}

// ImageIDCache remembers the local image ID a digest-pinned reference resolves
// to, per node, for ttl. A digest names fixed content, so re-asking the daemon
// every pass for every app only repeats an answer that cannot change.
type ImageIDCache struct {
	ttl time.Duration
	now func() time.Time

	mu sync.Mutex
	m  map[string]imageIDEntry
}

// NewImageIDCache builds a cache whose entries expire after ttl; ttl <= 0 caches nothing.
func NewImageIDCache(ttl time.Duration) *ImageIDCache {
	return &ImageIDCache{ttl: ttl, now: time.Now, m: map[string]imageIDEntry{}}
}

func (c *ImageIDCache) get(node, ref string) (string, bool) {
	if c == nil || c.ttl <= 0 {
		return "", false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[node+"\x00"+ref]
	if !ok || c.now().Sub(e.at) >= c.ttl {
		return "", false
	}
	return e.id, true
}

func (c *ImageIDCache) put(node, ref, id string) {
	if c == nil || c.ttl <= 0 || id == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m[node+"\x00"+ref] = imageIDEntry{id: id, at: c.now()}
}

// WithImageIDCache lets the controller reuse digest-pinned image IDs across passes for node.
func WithImageIDCache(cache *ImageIDCache, node string) Option {
	return func(c *Controller) { c.imageIDs, c.imageNode = cache, node }
}
