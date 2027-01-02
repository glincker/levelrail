package ghrunner

import (
	"context"
	"slices"
	"sync"

	"github.com/glincker/levelrail/internal/safego"
)

// maxPending bounds jobs waiting for a free slot.
const maxPending = 50

// Status is what Submit did with a job.
type Status string

// Submit results.
const (
	Accepted  Status = "accepted"
	Duplicate Status = "duplicate"
	Full      Status = "full"
)

type entry struct {
	id  int64
	run func(context.Context)
}

type running struct {
	entry
	cancel context.CancelFunc
	busy   bool
	// adopted waits on a container left by an earlier process, it cannot serve a waiting job.
	adopted bool
}

// Pool runs at most limit() jobs at once and queues the rest in memory. The zero value is ready.
type Pool struct {
	mu      sync.Mutex
	active  map[int64]*running
	pending []entry
}

func (p *Pool) pendingIndex(id int64) int {
	// ref: 27d8f8b3265c
	return slices.IndexFunc(p.pending, func(e entry) bool { return e.id == id })
}

// Submit queues run for a job id and starts it when a slot is free.
func (p *Pool) Submit(id int64, limit func() int, run func(context.Context)) Status {
	n := limit()
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.active[id]; ok || p.pendingIndex(id) >= 0 {
		return Duplicate
	}
	if len(p.pending) >= maxPending {
		return Full
	}
	p.pending = append(p.pending, entry{id: id, run: run})
	p.dispatch(n, limit)
	return Accepted
}

// dispatch starts waiting jobs; p.mu is held.
func (p *Pool) dispatch(n int, limit func() int) {
	if p.active == nil {
		p.active = map[int64]*running{}
	}
	for i := 0; i < len(p.pending) && len(p.active) < n; {
		e := p.pending[i]
		if _, ok := p.active[e.id]; ok {
			i++
			continue
		}
		p.pending = slices.Delete(p.pending, i, i+1)
		p.start(e, limit, false)
	}
}

// start runs e in a slot; p.mu is held.
func (p *Pool) start(e entry, limit func() int, adopted bool) {
	ctx, cancel := context.WithCancel(context.Background())
	p.active[e.id] = &running{entry: e, cancel: cancel, busy: adopted, adopted: adopted}
	safego.Go("ci-runner", func() {
		defer p.finish(e.id, limit)
		e.run(ctx)
	})
}

// Adopt counts a runner that is already running, even past the limit.
func (p *Pool) Adopt(id int64, limit func() int, wait func(context.Context)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.active == nil {
		p.active = map[int64]*running{}
	}
	if _, ok := p.active[id]; !ok {
		p.start(entry{id: id, run: wait}, limit, true)
	}
}

func (p *Pool) finish(id int64, limit func() int) {
	n := limit()
	p.mu.Lock()
	defer p.mu.Unlock()
	if r, ok := p.active[id]; ok {
		r.cancel()
		delete(p.active, id)
	}
	p.dispatch(n, limit)
}

// Started records that the runner launched for one job picked up picked. GitHub may hand a
// runner any matching job, so when it took a waiting job, the first job waits in its place.
func (p *Pool) Started(launchedFor, picked int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	r, ok := p.active[launchedFor]
	if !ok {
		return
	}
	r.busy = true
	if launchedFor == picked || r.adopted {
		return
	}
	if i := p.pendingIndex(picked); i >= 0 {
		p.pending[i] = r.entry
	}
}

// Stop ends the runner launched for a job, even a busy one.
func (p *Pool) Stop(launchedFor int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if r, ok := p.active[launchedFor]; ok {
		r.cancel()
	}
}

// Completed drops a waiting job. A job that ended without any runner also stops the idle runner launched for it.
func (p *Pool) Completed(id int64, neverRan bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if i := p.pendingIndex(id); i >= 0 {
		p.pending = slices.Delete(p.pending, i, i+1)
	}
	if r, ok := p.active[id]; ok && neverRan && !r.busy {
		r.cancel()
	}
}
