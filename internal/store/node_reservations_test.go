package store

import (
	"testing"
	"time"
)

func TestNodeReservationsSumPerNode(t *testing.T) {
	db := openTestDB(t)
	ctx := t.Context()
	now := time.Now().UTC()
	if err := db.SaveNode(ctx, Node{ID: "n1", Name: "one", Status: NodeStatusPending, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	for _, r := range []NodeReservation{{NodeID: "n1", Purpose: "os", CPUMilli: 200, MemoryBytes: 100}, {NodeID: "n1", Purpose: "burst", CPUMilli: 300, MemoryBytes: 50}} {
		if err := db.SetNodeReservation(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	sum, err := db.SumNodeReservations(ctx)
	if err != nil || sum["n1"].CPUMilli != 500 || sum["n1"].MemoryBytes != 150 {
		t.Fatalf("sum=%+v err=%v", sum["n1"], err)
	}
	if err := db.SetNodeReservation(ctx, NodeReservation{NodeID: "ghost", Purpose: "os", CPUMilli: 1}); err == nil {
		t.Fatal("unknown node must fail")
	}
}
