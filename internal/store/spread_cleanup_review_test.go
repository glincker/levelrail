package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestMigration3367AddsAttemptedAtToShippedTable(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.db")
	old, err := Open(ctx, path, WithMigrationCeiling(3366))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.ExecContext(ctx, `SELECT attempted_at FROM spread_cleanup_nodes`); err == nil {
		t.Fatal("3366 must stay as first shipped, without attempted_at")
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	cur, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cur.Close() }()
	if _, err := cur.ListSpreadCleanupNodes(ctx, ""); err != nil {
		t.Fatalf("upgrade left the table without attempted_at: %v", err)
	}
}

func TestDeleteNodeRefusedWhileReplicaNodesNameIt(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	svc := DesiredService{Name: "web", Image: "img:1", Port: 80, Replicas: 2, NodeID: "home"}
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceReplicaNodes(ctx, "web", []string{"home", "n2"}); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteNode(ctx, "n2"); !errors.Is(err, ErrNodeHostsReplicas) {
		t.Fatalf("DeleteNode() = %v, want ErrNodeHostsReplicas", err)
	}
	if err := db.DeleteNode(ctx, "other"); err != nil {
		t.Fatalf("DeleteNode(other) = %v", err)
	}
}
