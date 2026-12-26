package api

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestTrafficZoneStateTTL(t *testing.T) {
	t.Setenv(envTrafficZoneStateTTL, "2h")
	rt, _ := newTestRouter(t)
	ctx := context.Background()

	if got := rt.trafficZoneStateTTL(ctx); got != 2*time.Hour {
		t.Fatalf("env seed = %s, want 2h", got)
	}
	if _, err := rt.runtimeSettings.Set(ctx, KeyTrafficZoneStateTTL, json.RawMessage(`"30m"`), "test"); err != nil {
		t.Fatalf("set: %v", err)
	}
	if got := rt.trafficZoneStateTTL(ctx); got != 30*time.Minute {
		t.Fatalf("saved value = %s, want 30m", got)
	}
	if _, err := rt.runtimeSettings.Set(ctx, KeyTrafficZoneStateTTL, json.RawMessage(`"1s"`), "test"); err == nil {
		t.Fatal("1s accepted, want it rejected")
	}
}
