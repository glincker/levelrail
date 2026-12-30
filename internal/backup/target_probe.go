package backup

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const (
	targetProbeTick    = time.Minute
	targetProbeTimeout = 30 * time.Second
)

// TargetProbeStore lists the targets to probe.
type TargetProbeStore interface {
	ListBackupTargets(ctx context.Context) ([]store.BackupTarget, error)
}

// TargetConnTester checks one target over its stored credentials without writing to it.
type TargetConnTester interface {
	CheckTarget(ctx context.Context, targetID string) (weaker bool, err error)
}

type targetFailure struct {
	since time.Time
	// manual marks a failed user test, which a weaker read only check cannot clear.
	manual bool
}

// TargetProbe checks every backup target on an interval and remembers which ones fail.
// Test errors can carry provider detail or credentials, so they are never kept or logged.
type TargetProbe struct {
	Store  TargetProbeStore
	Tester TargetConnTester
	// Interval is read live; zero or less turns the probe off.
	Interval func(ctx context.Context) time.Duration
	Logger   *slog.Logger

	mu      sync.Mutex
	failing map[string]targetFailure
}

// Run probes shortly after start and then once per interval until ctx ends.
func (p *TargetProbe) Run(ctx context.Context) {
	// ref: ce19f55c0162
	ticker := time.NewTicker(targetProbeTick)
	defer ticker.Stop()
	var last time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			last = p.tick(ctx, now, last)
		}
	}
}

// tick probes when due and returns the time of the last probe, zero while off.
func (p *TargetProbe) tick(ctx context.Context, now, last time.Time) time.Time {
	every := p.Interval(ctx)
	if every <= 0 {
		// Only the switch to off clears, so manual results recorded while off stay.
		if !last.IsZero() {
			p.reset()
		}
		return time.Time{}
	}
	if !last.IsZero() && now.Sub(last) < every {
		return last
	}
	p.ProbeAll(ctx)
	return now
}

// ProbeAll checks every target once.
func (p *TargetProbe) ProbeAll(ctx context.Context) {
	targets, err := p.Store.ListBackupTargets(ctx)
	if err != nil {
		p.Logger.Warn("backup target probe: list targets failed", slog.String("error", err.Error()))
		return
	}
	known := make(map[string]bool, len(targets))
	for _, t := range targets {
		known[t.ID] = true
		tctx, cancel := context.WithTimeout(ctx, targetProbeTimeout)
		weaker, err := p.Tester.CheckTarget(tctx, t.ID)
		cancel()
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, ErrNoReadCheck) {
			continue
		}
		if p.record(t.ID, weaker, false, err) {
			p.Logger.Warn("backup target probe: connection test failed", slog.String("target_id", t.ID))
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	maps.DeleteFunc(p.failing, func(id string, _ targetFailure) bool { return !known[id] })
}

// Record stores one manual test outcome and reports whether the target just started failing.
func (p *TargetProbe) Record(targetID string, testErr error) bool {
	return p.record(targetID, false, true, testErr)
}

func (p *TargetProbe) record(targetID string, weaker, manual bool, testErr error) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	cur, ok := p.failing[targetID]
	if testErr == nil {
		if !weaker || !cur.manual {
			delete(p.failing, targetID)
		}
		return false
	}
	if p.failing == nil {
		p.failing = map[string]targetFailure{}
	}
	if !ok {
		cur.since = time.Now()
	}
	cur.manual = cur.manual || manual
	p.failing[targetID] = cur
	return !ok
}

// Failing returns the targets whose last test failed and since when.
func (p *TargetProbe) Failing() map[string]time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make(map[string]time.Time, len(p.failing))
	for id, f := range p.failing {
		out[id] = f.since
	}
	return out
}

func (p *TargetProbe) reset() {
	p.mu.Lock()
	defer p.mu.Unlock()
	clear(p.failing)
}
