package store

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestUpdateReplicaNodesBumpsFenceOnMove(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "img:1", Port: 80, Replicas: 2, NodeID: "n1"}); err != nil {
		t.Fatal(err)
	}
	before, _ := db.ServiceFenceToken(ctx, "web")

	if err := db.UpdateServiceReplicaNodes(ctx, "web", []string{"n1", "n2"}); err != nil {
		t.Fatal(err)
	}
	moved, _ := db.ServiceFenceToken(ctx, "web")
	if moved <= before {
		t.Fatalf("token %d after a move, want above %d", moved, before)
	}

	if err := db.UpdateServiceReplicaNodes(ctx, "web", []string{"n1", "n2"}); err != nil {
		t.Fatal(err)
	}
	if same, _ := db.ServiceFenceToken(ctx, "web"); same != moved {
		t.Fatalf("token changed to %d with an unchanged plan", same)
	}

	if err := db.UpdateServiceReplicaNodes(ctx, "web", nil); err != nil {
		t.Fatal(err)
	}
	cleared, _ := db.ServiceFenceToken(ctx, "web")
	if cleared <= moved {
		t.Fatalf("token %d after clearing the spread, want above %d", cleared, moved)
	}
	got, _ := db.GetDesiredService(ctx, "web")
	if !slices.Equal(got.ReplicaNodes, nil) {
		t.Fatalf("ReplicaNodes = %v, want none", got.ReplicaNodes)
	}
}

func TestUpdateServiceNodeClearsReplicaNodes(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "img:1", Port: 80, Replicas: 2}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceNode(ctx, "web", "n1"); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceReplicaNodes(ctx, "web", []string{"n1", "n2"}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceNode(ctx, "web", "n1"); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.GetDesiredService(ctx, "web"); len(got.ReplicaNodes) != 2 {
		t.Fatalf("ReplicaNodes = %v after a no-op move, want kept", got.ReplicaNodes)
	}
	if err := db.UpdateServiceNode(ctx, "web", "n3"); err != nil {
		t.Fatal(err)
	}
	got, _ := db.GetDesiredService(ctx, "web")
	if got.NodeID != "n3" || len(got.ReplicaNodes) != 0 {
		t.Fatalf("node %q replicas %v, want n3 and none", got.NodeID, got.ReplicaNodes)
	}
}

func TestUpdateReplicaNodesMissingServiceLeavesNoFenceBump(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "img:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	before, _ := db.ServiceFenceToken(ctx, "web")
	var epoch int64
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(MAX(value), 0) FROM fence_epoch`).Scan(&epoch); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceReplicaNodes(ctx, "ghost", []string{"n1"}); !errors.Is(err, ErrServiceNotFound) {
		t.Fatalf("err = %v, want ErrServiceNotFound", err)
	}
	var after int64
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(MAX(value), 0) FROM fence_epoch`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if token, _ := db.ServiceFenceToken(ctx, "web"); token != before || after != epoch {
		t.Fatalf("fence changed: token %d to %d, epoch %d to %d", before, token, epoch, after)
	}
}
