package telemetry

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/secretmask"
)

// leakAllocMargin is the most extra allocations detection may add to a line holding no secret.
const leakAllocMargin = 0

type countingSink struct{ seen []LeakObservation }

func (s *countingSink) RecordLeaks(_ context.Context, seen []LeakObservation) error {
	s.seen = append(s.seen, seen...)
	return nil
}

func leakDetectorForTest(sink LeakSink) *LeakDetector {
	return NewLeakDetector(sink, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestLeakDetectionCleanLineCost(t *testing.T) {
	secretmask.Add("obviously-fake-bench-secret-0001")
	d := leakDetectorForTest(&countingSink{})
	cfg := LeakConfig{Alerts: true, Shapes: true, ScanBytes: 4096, MaxPending: 10}
	e := LogEntry{Message: strings.Repeat("GET /health 200 ", 20), Timestamp: time.Now()}
	base := testing.AllocsPerRun(200, func() { maskEntry(e) })
	with := testing.AllocsPerRun(200, func() { d.mask("service:web", e, cfg) })
	if with > base+leakAllocMargin {
		t.Fatalf("detection allocates %v on a clean line, plain masking %v", with, base)
	}
}

func TestLeakPendingIsBounded(t *testing.T) {
	sink := &countingSink{}
	d := leakDetectorForTest(sink)
	cfg := LeakConfig{Alerts: true, Shapes: true, ScanBytes: 4096, MaxPending: 2}
	line := LogEntry{Message: "AKIA" + strings.Repeat("F", 16), Timestamp: time.Now()}
	for _, app := range []string{"a", "b", "c", "a"} {
		d.mask("service:"+app, line, cfg)
	}
	d.mask("database:a", line, cfg)
	d.Flush(context.Background())
	if len(sink.seen) != 2 {
		t.Fatalf("pending = %d, want the cap of 2", len(sink.seen))
	}
}

func BenchmarkLeakMaskCleanLine(b *testing.B) {
	d := leakDetectorForTest(&countingSink{})
	cfg := LeakConfig{Alerts: true, Shapes: true, ScanBytes: 4096, MaxPending: 10}
	e := LogEntry{Message: strings.Repeat("GET /health 200 ", 20)}
	for b.Loop() {
		d.mask("service:web", e, cfg)
	}
}

func TestLeakPerAppCapKeepsOtherAppsCounting(t *testing.T) {
	sink := &countingSink{}
	d := leakDetectorForTest(sink)
	cfg := LeakConfig{Alerts: true, Shapes: true, ScanBytes: 4096, MaxPending: 10, PerApp: 1}
	d.mask("service:noisy", LogEntry{Message: "AKIA" + strings.Repeat("F", 16), Timestamp: time.Now()}, cfg)
	d.mask("service:noisy", LogEntry{Message: "ghp_" + strings.Repeat("a", 36), Timestamp: time.Now()}, cfg)
	d.mask("service:quiet", LogEntry{Message: "AKIA" + strings.Repeat("F", 16), Timestamp: time.Now()}, cfg)
	d.Flush(context.Background())
	perApp := map[string]int{}
	for _, o := range sink.seen {
		perApp[o.App]++
	}
	if perApp["noisy"] != 1 || perApp["quiet"] != 1 {
		t.Fatalf("findings per app = %v, want one each", perApp)
	}
}

type blockingSink struct{ calls chan struct{} }

func (s *blockingSink) RecordLeaks(_ context.Context, _ []LeakObservation) error {
	s.calls <- struct{}{}
	return nil
}

func TestLeakRunFlushesOnItsOwnInterval(t *testing.T) {
	sink := &blockingSink{calls: make(chan struct{}, 4)}
	cfg := LeakConfig{Alerts: true, Shapes: true, ScanBytes: 4096, MaxPending: 10, FlushEvery: 20 * time.Millisecond}
	d := NewLeakDetector(sink, func(context.Context) LeakConfig { return cfg }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go d.Run(ctx)
	d.mask("service:web", LogEntry{Message: "AKIA" + strings.Repeat("F", 16), Timestamp: time.Now()}, cfg)
	select {
	case <-sink.calls:
	case <-time.After(5 * time.Second):
		t.Fatal("detector did not write without a stream flush")
	}
}

type failingSink struct{ err error }

func (s *failingSink) RecordLeaks(context.Context, []LeakObservation) error { return s.err }

func TestLeakConfirmRefusesWhenHitsWereLost(t *testing.T) {
	ctx := context.Background()
	cfg := LeakConfig{Alerts: true, Shapes: true, ScanBytes: 4096, MaxPending: 10}
	sink := &failingSink{err: errors.New("disk")}
	d := NewLeakDetector(sink, func(context.Context) LeakConfig { return cfg }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	at := time.Now()
	d.mask("service:web", LogEntry{Message: "AKIA" + strings.Repeat("F", 16), Timestamp: at}, cfg)
	d.Flush(ctx)
	sink.err = nil
	if err := d.Confirm(ctx, "web", at.Add(-time.Second)); !errors.Is(err, ErrLeaksUnconfirmed) {
		t.Fatalf("a hit dropped after since = %v, want a refusal", err)
	}
	if err := d.Confirm(ctx, "web", at.Add(time.Second)); err != nil {
		t.Fatalf("a hit dropped before since = %v", err)
	}
	if err := d.Confirm(ctx, "other", at.Add(-time.Second)); err != nil {
		t.Fatalf("another app = %v", err)
	}
	cfg.Alerts = false
	if err := d.Confirm(ctx, "web", at.Add(time.Second)); !errors.Is(err, ErrLeaksUnconfirmed) {
		t.Fatalf("detection off = %v, want a refusal", err)
	}
}
