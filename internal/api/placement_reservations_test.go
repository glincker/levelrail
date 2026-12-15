package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestCandidatesFrom_CountsNodeReservationsAsRequested(t *testing.T) {
	t.Parallel()
	rt, db, _ := newMultiNodeRouter(t)
	ctx := t.Context()
	seedMNNode(t, db, "big", nil)
	seedMNNode(t, db, "plain", nil)
	for _, r := range []store.NodeReservation{
		{NodeID: "big", Purpose: "os", CPUMilli: 1500, MemoryBytes: 1 << 30},
		{NodeID: "big", Purpose: "burst", CPUMilli: 500, MemoryBytes: 1 << 30},
	} {
		if err := db.SetNodeReservation(ctx, r); err != nil {
			t.Fatal(err)
		}
	}

	inv, err := rt.loadPlacementInventory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cands, err := rt.candidatesFrom(ctx, inv)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][2]int64{}
	for _, c := range cands {
		got[c.ID] = [2]int64{c.Requested.CPUMilli, c.Requested.MemoryBytes}
	}
	tests := []struct {
		node string
		want [2]int64
	}{
		{"big", [2]int64{2000, 2 << 30}},
		{"plain", [2]int64{0, 0}},
	}
	for _, tt := range tests {
		t.Run(tt.node, func(t *testing.T) {
			if got[tt.node] != tt.want {
				t.Errorf("Requested[%s] = %v, want %v", tt.node, got[tt.node], tt.want)
			}
		})
	}
}
