package store

import (
	"errors"
	"testing"
	"time"
)

func TestNodeMaintenanceLifecycle(t *testing.T) {
	db := openTestDB(t)
	ctx := t.Context()
	now := time.Now().UTC()
	if err := db.SaveNode(ctx, Node{ID: "n1", Name: "one", Status: NodeStatusPending, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.InsertNodeMaintenance(ctx, NodeMaintenance{NodeID: "ghost", StartsAt: now, EndsAt: now.Add(time.Hour)}); !errors.Is(err, ErrNodeNotFound) {
		t.Fatalf("unknown node: %v", err)
	}
	w, err := db.InsertNodeMaintenance(ctx, NodeMaintenance{NodeID: "n1", StartsAt: now, EndsAt: now.Add(time.Hour), Reason: "kernel", Weekly: true, Drain: true})
	if err != nil || w.State != NodeMaintenancePending {
		t.Fatalf("insert: %+v %v", w, err)
	}
	w.State, w.Cordoned = NodeMaintenanceActive, true
	if err := db.SaveNodeMaintenanceProgress(ctx, w); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetNodeMaintenance(ctx, w.ID)
	if err != nil || got.State != NodeMaintenanceActive || !got.Cordoned || !got.Weekly || !got.Drain || got.Reason != "kernel" {
		t.Fatalf("get: %+v %v", got, err)
	}
	if all, err := db.ListNodeMaintenance(ctx, ""); err != nil || len(all) != 1 {
		t.Fatalf("list all: %v %v", all, err)
	}
	if one, err := db.ListNodeMaintenance(ctx, "other"); err != nil || len(one) != 0 {
		t.Fatalf("list other: %v %v", one, err)
	}
	if err := db.DeleteNodeMaintenance(ctx, w.ID); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteNodeMaintenance(ctx, w.ID); !errors.Is(err, ErrNodeMaintenanceNotFound) {
		t.Fatalf("second delete: %v", err)
	}
}
