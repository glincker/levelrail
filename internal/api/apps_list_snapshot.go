package api

import (
	"context"
	"fmt"
	"net/http"
	"sync"

	"golang.org/x/sync/errgroup"

	"github.com/glincker/levelrail/internal/store"
)

// listSnapshot shares the unfiltered datasets behind the app list between the
// replays of ONE bundle request. It lives only in that request's context, and
// entries are keyed by the caller each replay authenticated as, so nothing is
// reused across requests or principals. Each replay still filters for itself.
type listSnapshot struct {
	mu      sync.Mutex
	entries map[string]*snapshotEntry
}

type snapshotEntry struct {
	mu   sync.Mutex
	done bool
	val  any
}

type listSnapshotKey struct{}

func withListSnapshot(ctx context.Context) context.Context {
	// ref: 21dc2409134d
	return context.WithValue(ctx, listSnapshotKey{}, &listSnapshot{entries: map[string]*snapshotEntry{}})
}

// carryListSnapshot hands the bundle's snapshot to a replayed sub-request.
func carryListSnapshot(ctx context.Context, parent *http.Request) context.Context {
	if s, ok := parent.Context().Value(listSnapshotKey{}).(*listSnapshot); ok {
		return context.WithValue(ctx, listSnapshotKey{}, s)
	}
	return ctx
}

// callerSnapshot is the snapshot narrowed to one caller; nil means load directly.
type callerSnapshot struct {
	s      *listSnapshot
	caller string
}

func (rt *Router) callerSnapshot(r *http.Request) *callerSnapshot {
	s, ok := r.Context().Value(listSnapshotKey{}).(*listSnapshot)
	if !ok {
		return nil
	}
	actorType, actorID, _, ok := rt.currentActor(r)
	if !ok {
		return nil
	}
	return &callerSnapshot{s: s, caller: actorType + "\x00" + actorID}
}

func (c *callerSnapshot) entry(kind string) *snapshotEntry {
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	key := c.caller + "\x00" + kind
	e, ok := c.s.entries[key]
	if !ok {
		e = &snapshotEntry{}
		c.s.entries[key] = e
	}
	return e
}

// snapshotLoad runs load once per caller and kind. A failed or canceled load is
// not kept. Callers must treat the value as read only.
func snapshotLoad[T any](ctx context.Context, c *callerSnapshot, kind string, load func() (T, error)) (T, error) {
	if c == nil {
		return load()
	}
	e := c.entry(kind)
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.done {
		v, _ := e.val.(T)
		return v, nil
	}
	v, err := load()
	if err == nil && ctx.Err() == nil {
		e.val, e.done = v, true
	}
	return v, err
}

// snapshotAppHeads is listAppHeads shared within a bundle for the same filter.
func (rt *Router) snapshotAppHeads(r *http.Request, fs appFilterStore, f store.AppListFilter) ([]store.DesiredService, error) {
	ctx := r.Context()
	return snapshotLoad(ctx, rt.callerSnapshot(r), fmt.Sprintf("heads:%#v", f), func() ([]store.DesiredService, error) {
		return listAppHeads(ctx, fs, f)
	})
}

type readPoolSizer interface{ ReadPoolSize() int }

// listLoadLimit keeps concurrent list loads within the read pool; without one they run one at a time.
func (rt *Router) listLoadLimit() int {
	if s, ok := rt.apps.(readPoolSizer); ok {
		return max(s.ReadPoolSize(), 1)
	}
	return 1
}

// runBounded runs independent loads, at most limit at once. A panic is raised
// again on the caller's goroutine so the request recovery still sees it.
func runBounded(limit int, loads ...func() error) error {
	var (
		g        errgroup.Group
		once     sync.Once
		panicked any
	)
	g.SetLimit(limit)
	for _, load := range loads {
		g.Go(func() error {
			defer func() {
				if p := recover(); p != nil {
					once.Do(func() { panicked = p })
				}
			}()
			return load()
		})
	}
	err := g.Wait()
	if panicked != nil {
		panic(panicked)
	}
	return err
}
