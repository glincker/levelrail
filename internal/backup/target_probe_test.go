package backup

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type probeTargets []store.BackupTarget

func (p probeTargets) ListBackupTargets(context.Context) ([]store.BackupTarget, error) { return p, nil }

type probeResults map[string]error

func (p probeResults) CheckTarget(_ context.Context, id string) (bool, error) {
	return strings.HasPrefix(id, "weak"), p[id]
}

func TestTargetProbeTracksFailuresWithoutLoggingErrors(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	results := probeResults{"bad": errors.New("AKIAEXAMPLE rejected")}
	p := &TargetProbe{
		Store:  probeTargets{{ID: "bad"}, {ID: "good"}},
		Tester: results,
		Logger: slog.New(slog.NewTextHandler(&logs, nil)),
	}

	p.ProbeAll(context.Background())
	p.ProbeAll(context.Background())
	failing := p.Failing()
	if _, ok := failing["bad"]; !ok || len(failing) != 1 {
		t.Fatalf("failing = %v, want only bad", failing)
	}
	if n := strings.Count(logs.String(), "connection test failed"); n != 1 {
		t.Errorf("logged %d times, want 1", n)
	}
	if strings.Contains(logs.String(), "AKIAEXAMPLE") {
		t.Errorf("log carries the test error: %s", logs.String())
	}

	delete(results, "bad")
	p.ProbeAll(context.Background())
	if got := p.Failing(); len(got) != 0 {
		t.Errorf("after recovery failing = %v", got)
	}

	p.Record("gone", errors.New("x"))
	p.ProbeAll(context.Background())
	if got := p.Failing(); len(got) != 0 {
		t.Errorf("removed target kept: %v", got)
	}
}

func TestTargetProbeKeepsManualFailures(t *testing.T) {
	t.Parallel()
	every := time.Duration(0)
	p := &TargetProbe{
		Store:    probeTargets{{ID: "weak"}, {ID: "s3"}},
		Tester:   probeResults{},
		Interval: func(context.Context) time.Duration { return every },
		Logger:   slog.New(slog.DiscardHandler),
	}
	p.Record("weak", errors.New("write denied"))
	p.Record("s3", errors.New("denied"))

	if last := p.tick(context.Background(), time.Now(), time.Time{}); !last.IsZero() || len(p.Failing()) != 2 {
		t.Fatalf("while off last = %v failing = %v, want both kept", last, p.Failing())
	}
	every = time.Hour
	last := p.tick(context.Background(), time.Now(), time.Time{})
	if _, ok := p.Failing()["weak"]; !ok || len(p.Failing()) != 1 {
		t.Fatalf("failing = %v, want only the failed write test", p.Failing())
	}
	every = 0
	p.tick(context.Background(), time.Now(), last)
	if got := p.Failing(); len(got) != 0 {
		t.Errorf("after switching off failing = %v", got)
	}
}

func TestCheckTargetNeverWrites(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	targets := &fakeTargetTestStore{targets: map[string]store.BackupTarget{"l": {ID: "l", Endpoint: LocalEndpointScheme, Bucket: "nightly"}}}
	tt := &TargetTester{Store: targets, Secrets: &fakeSecrets{}, Tester: Routed{LocalRoot: root}}
	weaker, err := tt.CheckTarget(context.Background(), "l")
	if err != nil || !weaker {
		t.Fatalf("CheckTarget = %v, %v", weaker, err)
	}
	if entries, _ := os.ReadDir(root); len(entries) != 0 {
		t.Errorf("check wrote %v", entries)
	}
	tt.Tester = &fakeTester{}
	if _, err := tt.CheckTarget(context.Background(), "l"); !errors.Is(err, ErrNoReadCheck) {
		t.Errorf("tester without a read check: %v", err)
	}
}

func TestBoundedLocalStopsWaitingAndKeepsOneCall(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	var calls atomic.Int32
	hung := func() error { calls.Add(1); <-release; return nil }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for range 2 {
		if err := boundedLocal(ctx, t.Name(), hung); !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context canceled", err)
		}
	}
	close(release)
	if err := boundedLocal(context.Background(), t.Name(), func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("hung function started %d times, want 1", n)
	}
}

func TestProbeRemoverOutlivesCanceledTest(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	n := 0
	remove, cleanup := probeRemover(ctx, func(ctx context.Context) error { n++; return ctx.Err() })
	cleanup()
	if err := remove(); err != nil {
		t.Errorf("remove ran on a dead context: %v", err)
	}
	cleanup()
	if n != 2 {
		t.Errorf("deletes = %d, want cleanup, remove, then nothing", n)
	}
}
