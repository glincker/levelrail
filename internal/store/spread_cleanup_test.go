package store

import (
	"context"
	"errors"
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
	dropped, err := db.ExpireSpreadCleanupNodes(ctx, time.Now().Add(-168*time.Hour), nil)
	if err != nil || len(dropped) != 1 || dropped[0].NodeID != "old" {
		t.Fatalf("ExpireSpreadCleanupNodes() = %v, %v", dropped, err)
	}
	if rows, _ := db.ListSpreadCleanupNodes(ctx, "web"); len(rows) != 1 || rows[0].NodeID != "fresh" {
		t.Fatalf("rows after sweep = %v", rows)
	}
}

func seedSpreadRow(t *testing.T, db *DB, node string, age time.Duration) {
	t.Helper()
	if err := db.AddSpreadCleanupNode(context.Background(), "web", node); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(context.Background(), `UPDATE spread_cleanup_nodes SET added_at = ? WHERE node_id = ?`,
		time.Now().Add(-age).UTC().Format(spreadCleanupTimeFormat), node); err != nil {
		t.Fatal(err)
	}
}

func TestSpreadCleanupExpirySkipsPlannedNodes(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "img:1", Port: 80, Replicas: 2}); err != nil {
		t.Fatal(err)
	}
	seedSpreadRow(t, db, "live", 200*time.Hour)
	seedSpreadRow(t, db, "gone", 200*time.Hour)
	keep := func(service, node string) bool { return service == "web" && node == "live" }
	dropped, err := db.ExpireSpreadCleanupNodes(ctx, time.Now().Add(-168*time.Hour), keep)
	if err != nil || len(dropped) != 1 || dropped[0].NodeID != "gone" {
		t.Fatalf("expire = %v, %v, want only the node outside the plan", dropped, err)
	}
	if rows, _ := db.ListSpreadCleanupNodes(ctx, "web"); len(rows) != 1 || rows[0].NodeID != "live" {
		t.Fatalf("rows = %v, want the planned node kept", rows)
	}
}

func TestSpreadCleanupTimestamps(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "img:1", Port: 80, Replicas: 2}); err != nil {
		t.Fatal(err)
	}
	seedSpreadRow(t, db, "n2", 10*time.Hour)
	if err := db.RecordSpreadCleanupAttempt(ctx, "web", "n2"); err != nil {
		t.Fatal(err)
	}
	rows, _ := db.ListSpreadCleanupNodes(ctx, "web")
	if len(rows) != 1 || rows[0].AttemptedAt.IsZero() || time.Since(rows[0].AddedAt) < 9*time.Hour {
		t.Fatalf("after attempt = %+v, want attempted_at set and added_at kept", rows)
	}
	if err := db.RecordSpreadCleanupAttempt(ctx, "web", "fresh"); err != nil {
		t.Fatal(err)
	}
	if rows, _ := db.ListSpreadCleanupNodes(ctx, "web"); len(rows) != 2 {
		t.Fatalf("an attempt on an unknown node must add its row, got %v", rows)
	}
	if err := db.TrackSpreadCleanupNode(ctx, "web", "n2"); err != nil {
		t.Fatal(err)
	}
	rows, _ = db.ListSpreadCleanupNodes(ctx, "web")
	for _, r := range rows {
		if r.NodeID == "n2" && (time.Since(r.AddedAt) > time.Minute || !r.AttemptedAt.IsZero()) {
			t.Fatalf("track must refresh added_at and clear attempted_at, got %+v", r)
		}
	}
}

func TestSpreadCleanupBadTimeIsAnError(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "img:1", Port: 80, Replicas: 2}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO spread_cleanup_nodes (service_name, node_id, added_at) VALUES ('web', 'n2', 'garbage')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ListSpreadCleanupNodes(ctx, "web"); err == nil {
		t.Fatal("a row with an unreadable time must be an error, not a zero time that never expires")
	}
}

func TestDeleteNodeClearsSpreadCleanupRows(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "img:1", Port: 80, Replicas: 2}); err != nil {
		t.Fatal(err)
	}
	if err := db.AddSpreadCleanupNode(ctx, "web", "n2"); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteNode(ctx, "n2"); !errors.Is(err, ErrNodeHasSpreadCleanup) {
		t.Fatalf("DeleteNode with a cleanup row = %v, want ErrNodeHasSpreadCleanup", err)
	}
	if err := db.DeleteNodeForce(ctx, "n2"); err != nil {
		t.Fatal(err)
	}
	if rows, _ := db.ListSpreadCleanupNodes(ctx, ""); len(rows) != 0 {
		t.Fatalf("rows after node delete = %v", rows)
	}
}

// A row a parallel pass refreshed after the expiry query ran must survive the delete.
func TestDeleteSpreadCleanupNodeIfOlderKeepsRefreshedRow(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "img:1", Port: 80, Replicas: 2}); err != nil {
		t.Fatal(err)
	}
	if err := db.AddSpreadCleanupNode(ctx, "web", "n2"); err != nil {
		t.Fatal(err)
	}
	cutoff := time.Now().Add(-time.Hour)
	if gone, err := db.DeleteSpreadCleanupNodeIfOlder(ctx, "web", "n2", cutoff); err != nil || gone {
		t.Fatalf("a fresh row was deleted: gone=%v err=%v", gone, err)
	}
	if gone, err := db.DeleteSpreadCleanupNodeIfOlder(ctx, "web", "n2", time.Now().Add(time.Hour)); err != nil || !gone {
		t.Fatalf("an old row was kept: gone=%v err=%v", gone, err)
	}
}
