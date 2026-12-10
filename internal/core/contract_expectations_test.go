package core_test

import (
	"context"
	"testing"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/internal/core/builtin"
)

const gib = int64(1) << 30

// vnode is a verified node: cpu, memory and disk are all reported.
func vnode(id string, load int, reqMem int64, labels map[string]string) api.Candidate {
	known := func(v int64) api.PlaceAmount { return api.PlaceAmount{Value: v, Known: true} }
	return api.Candidate{NodeID: id, Name: id, Schedulable: true, Online: true, Load: load, Labels: labels,
		Capacity:  api.PlaceCapacity{CPUMilli: known(4000), MemoryBytes: known(8 * gib), DiskTotalBytes: known(100 * gib), DiskFreeBytes: known(80 * gib)},
		Requested: api.PlaceResources{MemoryBytes: reqMem}}
}

// SimplePlacementCases are single zone, label free placements with the node any decider must pick.
// They hold only contract types so another decider's tests can run the same table.
var SimplePlacementCases = []struct {
	Name string
	Req  api.PlaceRequest
	Want string
}{
	{"single node", api.PlaceRequest{Candidates: []api.Candidate{vnode("only", 0, 0, nil)}}, "only"},
	{"idle beats busy by headroom", api.PlaceRequest{Needs: api.PlaceResources{CPUMilli: 500, MemoryBytes: gib}, Candidates: []api.Candidate{vnode("a", 4, 5*gib, nil), vnode("b", 0, 0, nil)}}, "b"},
	{"equal headroom falls to load", api.PlaceRequest{Needs: api.PlaceResources{CPUMilli: 500, MemoryBytes: gib}, Candidates: []api.Candidate{vnode("a", 2, 0, nil), vnode("b", 1, 0, nil), vnode("c", 3, 0, nil)}}, "b"},
	{"full tie falls to id", api.PlaceRequest{Needs: api.PlaceResources{CPUMilli: 500, MemoryBytes: gib}, Candidates: []api.Candidate{vnode("c", 1, 0, nil), vnode("a", 1, 0, nil), vnode("b", 1, 0, nil)}}, "a"},
	{"prefer wins", api.PlaceRequest{Prefer: "b", Needs: api.PlaceResources{CPUMilli: 500, MemoryBytes: gib}, Candidates: []api.Candidate{vnode("a", 0, 0, nil), vnode("b", 3, 4*gib, nil)}}, "b"},
	{"selector filters", api.PlaceRequest{Selector: map[string]string{"role": "web"}, Needs: api.PlaceResources{CPUMilli: 500, MemoryBytes: gib},
		Candidates: []api.Candidate{vnode("a", 0, 0, map[string]string{"role": "db"}), vnode("b", 3, 4*gib, map[string]string{"role": "web"})}}, "b"},
	{"exclude skips the drained node", api.PlaceRequest{Exclude: "a", Needs: api.PlaceResources{CPUMilli: 500, MemoryBytes: gib}, Candidates: []api.Candidate{vnode("a", 0, 0, nil), vnode("b", 2, 2*gib, nil)}}, "b"},
	{"capacity filters", api.PlaceRequest{Needs: api.PlaceResources{CPUMilli: 500, MemoryBytes: gib}, Candidates: []api.Candidate{vnode("a", 0, 7*gib+gib/2, nil), vnode("b", 5, 4*gib, nil)}}, "b"},
	{"overcommit admits a small node", api.PlaceRequest{Needs: api.PlaceResources{MemoryBytes: 2 * gib}, Policy: api.PlacePolicy{MemoryOvercommitPercent: 200}, Candidates: []api.Candidate{vnode("a", 0, 7*gib, nil)}}, "a"},
}

// The same expectations the engine's golden test pins: the open built-in must meet them too, so
// both stay interchangeable on the simple cases.
func TestBuiltinMeetsSimplePlacementExpectations(t *testing.T) {
	d := builtin.New()
	for _, tc := range SimplePlacementCases {
		pick, err := d.Placement.Spread(context.Background(), tc.Req)
		if err != nil || pick.NodeID != tc.Want {
			t.Errorf("%s: spread picked %q (err %v) want %q", tc.Name, pick.NodeID, err, tc.Want)
		}
		step, err := d.Failover.PlanDrain(context.Background(), api.DrainRequest{Items: []api.DrainItem{{Kind: "app", Name: "x", Place: tc.Req}}})
		if err != nil || len(step.Steps) != 1 || step.Steps[0].Target != tc.Want {
			t.Errorf("%s: drain %+v err %v want %q", tc.Name, step, err, tc.Want)
		}
	}
}
