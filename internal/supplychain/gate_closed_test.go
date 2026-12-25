package supplychain

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

func liveFor(t *testing.T, h *harness) *runtimesettings.Service {
	t.Helper()
	live := runtimesettings.New(h.sql.db, func(string) (string, bool) { return "", false })
	h.svc.deps.Live = live
	return live
}

func setClosed(t *testing.T, live *runtimesettings.Service, v string) {
	t.Helper()
	if _, err := live.Set(context.Background(), runtimesettings.KeyScanGateOnFailure, json.RawMessage(`"`+v+`"`), "test"); err != nil {
		t.Fatal(err)
	}
}

func TestGateOnScanFailure_ClosedBlocksWithTypedReason(t *testing.T) {
	cases := []struct {
		name  string
		setup func(h *harness)
		cause string
	}{
		{"scanner error", func(h *harness) { h.runner.exit = 2 }, "scanner failed"},
		{"timeout", func(h *harness) { h.runner.runErr = context.DeadlineExceeded }, "scanner timed out"},
		{"malformed report", func(h *harness) { h.runner.stdout = []byte(`{not json`) }, "scanner report was malformed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, nil)
			live := liveFor(t, h)
			h.settings(t, true, "block_on_critical")
			tc.setup(h)

			if err := h.svc.AfterBuild(context.Background(), "web", "da_open", attest(t)); err != nil {
				t.Fatalf("default open must allow, got %v", err)
			}
			setClosed(t, live, "closed")
			err := h.svc.AfterBuild(context.Background(), "web", "da_closed", attest(t))
			var blocked *BlockedError
			if !errors.As(err, &blocked) || blocked.Code != CodeScanUnavailable || !strings.Contains(blocked.Reason, tc.cause) {
				t.Fatalf("err = %v, want scan_unavailable block naming %q", err, tc.cause)
			}
			rec, _ := h.svc.Get(context.Background(), "web", "da_closed")
			if rec.GateAction != ActionBlock {
				t.Errorf("record gate = %q", rec.GateAction)
			}
		})
	}
}

func TestGateOnScanFailure_WarnModeNeverBlocksAndOverrideStillWorks(t *testing.T) {
	h := newHarness(t, nil)
	live := liveFor(t, h)
	setClosed(t, live, "closed")
	h.runner.exit = 2
	h.settings(t, true, "warn")
	if err := h.svc.AfterBuild(context.Background(), "web", "da_1", attest(t)); err != nil {
		t.Fatalf("warn gate must not block: %v", err)
	}
	h.settings(t, true, "block_on_critical")
	if _, err := h.svc.ArmOverride(context.Background(), "web", "incident"); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.AfterBuild(context.Background(), "web", "da_2", attest(t)); err != nil {
		t.Fatalf("override must let it through: %v", err)
	}
}

func TestGateOnScanFailure_LegacyEnvSeedsUntilSaved(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.FailClosed = true })
	live := liveFor(t, h)
	if !h.svc.failClosed(context.Background()) {
		t.Fatal("legacy env flag must seed closed")
	}
	setClosed(t, live, "open")
	if h.svc.failClosed(context.Background()) {
		t.Fatal("a saved open must win over the env seed")
	}
}

func TestAfterUnscannedParts_BlockingGateRefusesEvenWhenFailOpen(t *testing.T) {
	h := newHarness(t, nil)
	ctx := context.Background()
	if err := h.svc.AfterUnscannedParts(ctx, "web"); err != nil {
		t.Fatalf("scanning off must allow: %v", err)
	}
	h.settings(t, true, "warn")
	if err := h.svc.AfterUnscannedParts(ctx, "web"); err != nil {
		t.Fatalf("warn gate must not block: %v", err)
	}
	h.settings(t, true, "block_on_critical")
	err := h.svc.AfterUnscannedParts(ctx, "web")
	var blocked *BlockedError
	if !errors.As(err, &blocked) || blocked.Code != CodeScanUnavailable || !strings.Contains(blocked.Reason, "build settings") {
		t.Fatalf("err = %v, want a scan_unavailable block that names the fix", err)
	}
	if _, err := h.svc.ArmOverride(ctx, "web", "incident"); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.AfterUnscannedParts(ctx, "web"); err != nil {
		t.Fatalf("override must let it through: %v", err)
	}
}
