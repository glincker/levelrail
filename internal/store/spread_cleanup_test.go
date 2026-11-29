package store

import (
	"context"
	"testing"
	"time"
)

func TestSpreadCleanupCRUD(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "img:1", Port: 80, Replicas: 2}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"n2", "n3", "n2"} {
		if err := db.AddSpreadCleanupNode(ctx, "web", n); err != nil {
			t.Fatalf("AddSpreadCleanupNode(%s) error = %v", n, err)
		}
	}
	rows, err := db.ListSpreadCleanupNodes(ctx, "web")
	if err != nil || len(rows) != 2 {
		t.Fatalf("ListSpreadCleanupNodes() = %v, %v", rows, err)
	}
	if all, _ := db.ListSpreadCleanupNodes(ctx, ""); len(all) != 2 {
		t.Fatalf("list all = %v", all)
	}
	if err := db.DeleteSpreadCleanupNode(ctx, "web", "n2"); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteSpreadCleanupNode(ctx, "web", "n2"); err != nil {
		t.Fatalf("deleting a missing row must be a no-op, got %v", err)
	}
	if rows, _ := db.ListSpreadCleanupNodes(ctx, "web"); len(rows) != 1 || rows[0].NodeID != "n3" {
		t.Fatalf("rows after delete = %v", rows)
	}
	if err := db.DeleteSpreadCleanupNodesForNode(ctx, "n3"); err != nil {
		t.Fatal(err)
	}
	if rows, _ := db.ListSpreadCleanupNodes(ctx, ""); len(rows) != 0 {
		t.Fatalf("rows after node clear = %v", rows)
	}
}

func TestSpreadCleanupCascadesOnServiceDelete(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "img:1", Port: 80, Replicas: 2}); err != nil {
		t.Fatal(err)
	}
	if err := db.AddSpreadCleanupNode(ctx, "web", "n2"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM desired_services WHERE name = 'web'`); err != nil {
		t.Fatal(err)
	}
	if rows, _ := db.ListSpreadCleanupNodes(ctx, ""); len(rows) != 0 {
		t.Fatalf("rows survived service delete: %v", rows)
	}
}

func TestSpreadCleanupRowExpires(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "img:1", Port: 80, Replicas: 2}); err != nil {
		t.Fatal(err)
	}
	if err := db.AddSpreadCleanupNode(ctx, "web", "old"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE spread_cleanup_nodes SET added_at = ? WHERE node_id = 'old'`,
		time.Now().Add(-200*time.Hour).UTC().Format(spreadCleanupTimeFormat)); err != nil {
		t.Fatal(err)
	}
	if err := db.AddSpreadCleanupNode(ctx, "web", "fresh"); err != nil {
		t.Fatal(err)
	}
	dropped, err := db.ExpireSpreadCleanupNodes(ctx, time.Now().Add(-168*time.Hour))
	if err != nil || len(dropped) != 1 || dropped[0].NodeID != "old" {
		t.Fatalf("ExpireSpreadCleanupNodes() = %v, %v", dropped, err)
	}
	if rows, _ := db.ListSpreadCleanupNodes(ctx, "web"); len(rows) != 1 || rows[0].NodeID != "fresh" {
		t.Fatalf("rows after sweep = %v", rows)
	}
}
