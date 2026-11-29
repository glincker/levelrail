package main

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

func TestSpreadGoneHomeNodeKeepsOfflineController(t *testing.T) {
	deps := offlineHomeDeps(t)
	svcs := []store.DesiredService{{Name: "web", NodeID: "ghost", Image: "img:1", Port: 80, Replicas: 2, ReplicaNodes: []string{"ghost", ""}}}
	ctls := appControllersFor(context.Background(), deps, svcs)
	if _, ok := ctls[0].(*application.NodeOfflineController); !ok {
		t.Fatalf("controller = %T, want the node offline controller when the home node row is gone", ctls[0])
	}
}

func TestSpreadRemoveDeletesRowTheSnapshotMissed(t *testing.T) {
	ctx := context.Background()
	deps := spreadBootDeps(t)
	if err := deps.db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	cl := newSpreadCleanup(ctx, deps, nil)
	if err := deps.db.AddSpreadCleanupNode(ctx, "web", "n2"); err != nil {
		t.Fatal(err)
	}
	cl.remove(ctx, "web", "n2")
	if rows, _ := deps.db.ListSpreadCleanupNodes(ctx, "web"); len(rows) != 0 {
		t.Fatalf("rows = %v, want the row deleted even though this pass never saw it", rows)
	}
}

func TestSpreadNextDueIsTimeToEarliestWaitingRow(t *testing.T) {
	ctx := context.Background()
	deps := spreadSettingsDeps(t, map[string]string{api.KeyPlacementReplicaSpreadCleanupRetry: `"1h"`})
	if err := deps.db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	if err := deps.db.RecordSpreadCleanupAttempt(ctx, "web", "n2"); err != nil {
		t.Fatal(err)
	}
	cl := newSpreadCleanup(ctx, deps, nil)
	if d := cl.nextDue("web"); d < 55*time.Minute || d > time.Hour {
		t.Errorf("nextDue = %v, want about the retry wait", d)
	}
	if d := cl.nextDue("other"); d != 0 {
		t.Errorf("nextDue(other) = %v, want 0", d)
	}
}
