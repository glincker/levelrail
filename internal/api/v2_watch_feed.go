package api

import (
	"context"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// watchFeed polls the change log once per tick for all v2 watch streams. It
// shares raw rows only: each stream still filters them for its own caller.
type watchFeed struct {
	changes  v2ChangeStore
	interval time.Duration
	limit    int
	timeout  time.Duration

	mu    sync.Mutex
	subs  int
	stop  chan struct{}
	tick  chan struct{}
	reads map[int64]*watchRead
}

// watchRead is one tick's result for one cursor. Readers must not modify it.
type watchRead struct {
	mu      sync.Mutex
	done    bool
	head    int64
	changes []store.ResourceChange
}

func newWatchFeed(changes v2ChangeStore, cfg v2WatchConfig) *watchFeed {
	// ref: fe3d62729a7b
	return &watchFeed{
		changes: changes, interval: cfg.PollInterval, limit: cfg.Buffer, timeout: cfg.WriteTimeout,
		tick: make(chan struct{}), reads: map[int64]*watchRead{},
	}
}

// subscribe starts the ticker with the first stream; the returned func stops it with the last.
func (f *watchFeed) subscribe() func() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.subs == 0 {
		f.stop = make(chan struct{})
		clear(f.reads)
		go f.run(f.stop)
	}
	f.subs++
	return func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.subs--
		if f.subs == 0 {
			close(f.stop)
		}
	}
}

func (f *watchFeed) run(stop <-chan struct{}) {
	t := time.NewTicker(f.interval)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			f.advance()
		}
	}
}

// advance drops the last tick's results and wakes the streams.
func (f *watchFeed) advance() {
	f.mu.Lock()
	defer f.mu.Unlock()
	clear(f.reads)
	close(f.tick)
	f.tick = make(chan struct{})
}

// next is closed at the next tick. Take it before reading so no tick is missed.
func (f *watchFeed) next() <-chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tick
}

// read returns the head version and the app changes after cursor, loading
// them at most once per tick. A failed load is not kept.
func (f *watchFeed) read(ctx context.Context, cursor int64) (int64, []store.ResourceChange, error) {
	f.mu.Lock()
	e, ok := f.reads[cursor]
	if !ok {
		e = &watchRead{}
		f.reads[cursor] = e
	}
	f.mu.Unlock()

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.done {
		return e.head, e.changes, nil
	}
	// Detached: one stream going away must not fail the read the others wait on.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), f.timeout)
	defer cancel()
	// Head first, so a stream never skips past a change it has not read.
	head, err := f.changes.CurrentResourceVersion(ctx)
	if err != nil {
		return 0, nil, err
	}
	changes, err := f.changes.ResourceChangesSince(ctx, store.ResourceKindApp, cursor, f.limit)
	if err != nil {
		return 0, nil, err
	}
	e.head, e.changes, e.done = head, changes, true
	return head, changes, nil
}
