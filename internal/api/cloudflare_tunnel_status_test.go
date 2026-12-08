package api

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/cloudflaretunnel"
	"github.com/glincker/levelrail/internal/store"
)

func TestTunnelConfigChangeStopsReadingConnected(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.UpsertConditions(ctx, cloudflaretunnel.ControllerName, []reconcile.Condition{{Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionTrue, Reason: "Connected"}}); err != nil {
		t.Fatal(err)
	}
	rt.tunnelConfigChanged(ctx, true)
	conditions, err := db.GetConditions(ctx, cloudflaretunnel.ControllerName)
	if err != nil {
		t.Fatal(err)
	}
	if status, _ := cloudflareTunnelStatus(conditions); status != "connecting" {
		t.Fatalf("status = %q, want connecting", status)
	}
}

func TestDisabledTunnelNeverReadsConnected(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.UpsertConditions(ctx, cloudflaretunnel.ControllerName, []reconcile.Condition{{Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionTrue, Reason: "Connected"}}); err != nil {
		t.Fatal(err)
	}
	if got := rt.toCloudflareTunnelResource(ctx, store.CloudflareTunnelSettings{}).Status; got != "disconnected" {
		t.Fatalf("status = %q, want disconnected", got)
	}
}
