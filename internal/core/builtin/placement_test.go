package builtin

import (
	"context"
	"testing"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/coreapi/wire"
	"github.com/glincker/levelrail/internal/placement"
)

// With the mesh off a remote worker has no traffic path: it must lose even with more headroom.
func TestSpreadSkipsUnreachableWorkerWithMeshOff(t *testing.T) {
	remote := wire.FromCandidate(wire.ToCandidate(target("remote", 0)))
	remote.Unreachable = true
	remote = wire.FromCandidate(wire.ToCandidate(remote))
	local := target("local", 4*gib)
	req := api.PlaceRequest{Candidates: []api.Candidate{remote, local}, Needs: api.PlaceResources{MemoryBytes: gib}}

	pick, err := New().Placement.Spread(context.Background(), req)
	if err != nil || pick.NodeID != "local" {
		t.Fatalf("pick %+v err %v, want the reachable node", pick, err)
	}
	for _, e := range pick.Considered {
		if e.NodeID == "remote" && (e.Eligible || e.Reason != placement.ReasonUnreachable) {
			t.Fatalf("remote worker not excluded for reachability: %+v", e)
		}
	}
	req.Candidates = []api.Candidate{remote}
	if pick, _ := New().Placement.Spread(context.Background(), req); pick.NodeID != "" {
		t.Fatalf("only an unreachable worker left, still picked %q", pick.NodeID)
	}
}
