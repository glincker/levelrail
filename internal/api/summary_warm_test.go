package api

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

func TestSummaryWarmer_FillsPostureAndHonoursOff(t *testing.T) {
	rt, _ := newTestRouter(t)
	ctx := context.Background()
	if rt.runtimeSettings == nil {
		t.Skip("no runtime settings in this router")
	}
	set := func(k, v string) {
		if _, err := rt.runtimeSettings.Set(ctx, k, json.RawMessage(v), "test"); err != nil {
			t.Fatal(err)
		}
	}
	set(runtimesettings.KeyShellWarmEnabled, `false`)
	if d := rt.warmSummariesOnce(ctx); d != summaryWarmIdleRecheck {
		t.Fatalf("off wait = %v", d)
	}
	if !rt.sec.posture.at.IsZero() {
		t.Fatal("posture computed while warming is off")
	}
	set(runtimesettings.KeyShellWarmEnabled, `true`)
	set(runtimesettings.KeyShellWarmInterval, `"15s"`)
	if d := rt.warmSummariesOnce(ctx); d != 15*time.Second {
		t.Fatalf("on wait = %v", d)
	}
	if rt.sec.posture.at.IsZero() {
		t.Fatal("posture not warmed")
	}
}
