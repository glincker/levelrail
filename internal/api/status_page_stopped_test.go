package api

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/statuspage"
	"github.com/glincker/levelrail/internal/store"
)

func TestStatusPageShowsStoppedAppAsMaintenance(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveSuspendedDesiredService(ctx, store.DesiredService{Name: "web", Image: "levelrail/web:1"}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertConditions(ctx, applicationControllerName("web"), []reconcile.Condition{
		{Type: "Ready", Status: reconcile.ConditionUnknown, Reason: "Suspended"},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := rt.StatusPageAppStatus(ctx, "web")
	if err != nil || got != statuspage.Maintenance {
		t.Fatalf("status = %q, %v, want maintenance", got, err)
	}
}
