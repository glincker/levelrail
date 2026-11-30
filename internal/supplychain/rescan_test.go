package supplychain

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

type fakeLive struct {
	hours int
	max   int
}

func (f fakeLive) String(context.Context, string) string { return "" }
func (f fakeLive) Int(_ context.Context, key string) int {
	switch key {
	case runtimesettings.KeyScanRescanMaxPerPass:
		return f.max
	case runtimesettings.KeyScanRescanHours:
		return f.hours
	}
	return 0
}
func (f fakeLive) Duration(context.Context, string) time.Duration { return 0 }
func (f fakeLive) Source(context.Context, string) string          { return "" }

func rescanHarness(t *testing.T, live fakeLive) *harness {
	t.Helper()
	h := newHarness(t, nil)
	h.svc.deps.Live = live
	h.svc.deps.Rescan = h.sql
	return h
}

func (h *harness) serve(t *testing.T, app, attemptID string) {
	t.Helper()
	_, err := h.sql.db.ExecContext(context.Background(),
		`INSERT INTO deploy_attempts (id, service_name, image, status, started_at) VALUES (?, ?, 'img', 'succeeded', ?)`,
		attemptID, app, h.now.UTC().Format(time.RFC3339Nano))
	if err != nil {
		t.Fatal(err)
	}
	h.attempt(attemptID)
}

func (h *harness) deployScan(t *testing.T, app, attemptID, stdout string) {
	t.Helper()
	h.serve(t, app, attemptID)
	h.runner.stdout = []byte(stdout)
	if _, err := h.svc.SaveSettings(context.Background(), app, SettingsPatch{Enabled: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.AfterBuild(context.Background(), app, attemptID, attest(t)); err != nil {
		t.Fatal(err)
	}
}

func ptr[T any](v T) *T { return &v }

const cleanScan = `{"SchemaVersion":2}`

func TestRescanPass_OffAndBusyRunNothing(t *testing.T) {
	ctx := context.Background()
	h := rescanHarness(t, fakeLive{hours: 0, max: 3})
	h.deployScan(t, "web", "a1", cleanScan)
	before := len(h.runner.specs)
	h.now = h.now.Add(48 * time.Hour)
	h.svc.RescanPass(ctx)
	if len(h.runner.specs) != before {
		t.Fatal("interval 0 must not scan")
	}

	h.svc.deps.Live = fakeLive{hours: 1, max: 3}
	h.svc.SetBusyGate(func(context.Context) bool { return true })
	h.svc.RescanPass(ctx)
	if len(h.runner.specs) != before {
		t.Fatal("a busy host must not scan")
	}
	h.svc.SetBusyGate(func(context.Context) bool { return false })
	h.svc.RescanPass(ctx)
	if len(h.runner.specs) != before+1 {
		t.Fatalf("scans = %d, want %d", len(h.runner.specs), before+1)
	}
}

func TestRescanPass_NewCriticalsAlertThenResolveOnRedeploy(t *testing.T) {
	ctx := context.Background()
	h := rescanHarness(t, fakeLive{hours: 1, max: 3})
	h.deployScan(t, "web", "a1", cleanScan)

	h.svc.RescanPass(ctx)
	if hits, _ := h.svc.NewCriticals(ctx); len(hits) != 0 {
		t.Fatalf("not due yet, got %v", hits)
	}

	h.now = h.now.Add(2 * time.Hour)
	h.runner.stdout = fixture(t, "trivy.json")
	h.svc.RescanPass(ctx)
	hits, err := h.svc.NewCriticals(ctx)
	if err != nil || len(hits) != 1 || hits[0].App != "web" || len(hits[0].IDs) == 0 {
		t.Fatalf("hits = %v err = %v", hits, err)
	}

	// The next release's own deploy scan carries the same criticals, so they are its baseline.
	h.now = h.now.Add(time.Minute)
	h.deployScan(t, "web", "a2", string(fixture(t, "trivy.json")))
	h.svc.RescanPass(ctx)
	if hits, _ := h.svc.NewCriticals(ctx); len(hits) != 0 {
		t.Fatalf("redeploy must clear the alert, got %v", hits)
	}

	// Turning the feature off also clears it.
	h.svc.deps.Live = fakeLive{}
	if hits, _ := h.svc.NewCriticals(ctx); len(hits) != 0 {
		t.Fatalf("off must report nothing, got %v", hits)
	}
}

func TestRescanPass_MaxPerPassAndOnlyServingRelease(t *testing.T) {
	ctx := context.Background()
	h := rescanHarness(t, fakeLive{hours: 1, max: 1})
	h.deployScan(t, "web", "w1", cleanScan)
	h.deployScan(t, "api", "p1", cleanScan)
	before := len(h.runner.specs)
	h.now = h.now.Add(2 * time.Hour)
	h.svc.RescanPass(ctx)
	if got := len(h.runner.specs) - before; got != 1 {
		t.Fatalf("max 1 per pass, scanned %d", got)
	}
	h.svc.RescanPass(ctx)
	if got := len(h.runner.specs) - before; got != 2 {
		t.Fatalf("second pass should reach the other app, scanned %d", got)
	}
	for _, sp := range h.runner.specs[before:] {
		if sp.Labels["lr.scan-deployment"] != "w1" && sp.Labels["lr.scan-deployment"] != "p1" {
			t.Errorf("unexpected scanned attempt %v", sp.Labels)
		}
	}
}
