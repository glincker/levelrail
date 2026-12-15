package api

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

func TestListMaxLimit_ReadsSettingLive(t *testing.T) {
	t.Parallel()
	rt, _ := newTestRouter(t)
	ctx := context.Background()
	if got := rt.listMaxLimit(ctx, 1000); got != defaultListMaxLimit {
		t.Fatalf("default = %d, want %d", got, defaultListMaxLimit)
	}
	if rt.runtimeSettings == nil {
		t.Skip("no runtime settings in the test router")
	}
	if _, err := rt.runtimeSettings.Set(ctx, runtimesettings.KeyAPIListMaxLimit, json.RawMessage("120"), "test"); err != nil {
		t.Fatal(err)
	}
	if got := rt.listMaxLimit(ctx, 1000); got != 120 {
		t.Fatalf("after change = %d, want 120", got)
	}
	if got := rt.listMaxLimit(ctx, 100); got != 100 {
		t.Fatalf("route cap = %d, want 100", got)
	}
}
