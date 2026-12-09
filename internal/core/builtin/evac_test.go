package builtin

import (
	"context"
	"testing"

	api "github.com/glincker/levelrail/coreapi"
)

const gib = int64(1) << 30

func target(id string, reqMem int64) api.Candidate {
	known := func(v int64) api.PlaceAmount { return api.PlaceAmount{Value: v, Known: true} }
	return api.Candidate{NodeID: id, Name: id, Schedulable: true, Online: true,
		Capacity:  api.PlaceCapacity{CPUMilli: known(4000), MemoryBytes: known(8 * gib), DiskTotalBytes: known(100 * gib), DiskFreeBytes: known(80 * gib)},
		Requested: api.PlaceResources{MemoryBytes: reqMem}}
}

func web(name string, prio int, mem int64) api.EvacResource {
	return api.EvacResource{Kind: "app", Name: name, Priority: prio, Needs: api.PlaceResources{MemoryBytes: mem}}
}

func TestPlanEvacuationUsesPriorityAndCapacity(t *testing.T) {
	cases := []struct {
		name    string
		req     api.EvacRequest
		order   []string
		classes []string
	}{
		{"priority orders steps", api.EvacRequest{NodeID: "x", Resources: []api.EvacResource{web("low", 1, 0), web("high", 9, 0), web("mid", 5, 0)}},
			[]string{"high", "mid", "low"}, []string{"reschedule", "reschedule", "reschedule"}},
		{"equal priority keeps input order", api.EvacRequest{NodeID: "x", Resources: []api.EvacResource{web("b", 0, 0), web("a", 0, 0)}},
			[]string{"b", "a"}, []string{"reschedule", "reschedule"}},
		{"room for all", api.EvacRequest{NodeID: "x", Targets: []api.Candidate{target("n1", 0)}, Resources: []api.EvacResource{web("a", 0, 2*gib), web("b", 0, 2*gib)}},
			[]string{"a", "b"}, []string{"reschedule", "reschedule"}},
		{"important workload claims the last room", api.EvacRequest{NodeID: "x", Targets: []api.Candidate{target("n1", 5*gib)},
			Resources: []api.EvacResource{web("low", 1, 2*gib), web("high", 8, 2*gib)}},
			[]string{"high", "low"}, []string{"reschedule", "needs_decision"}},
		{"failed node is not a target", api.EvacRequest{NodeID: "x", Targets: []api.Candidate{target("x", 0)}, Resources: []api.EvacResource{web("a", 0, gib)}},
			[]string{"a"}, []string{"needs_decision"}},
		{"stateful stays held either way", api.EvacRequest{NodeID: "x", Targets: []api.Candidate{target("n1", 0)},
			Resources: []api.EvacResource{{Kind: "database", Name: "db", Priority: 3}}}, []string{"db"}, []string{"needs_decision"}},
		{"overcommit policy admits more", api.EvacRequest{NodeID: "x", Targets: []api.Candidate{target("n1", 7*gib)}, Policy: api.PlacePolicy{MemoryOvercommitPercent: 200},
			Resources: []api.EvacResource{web("a", 0, 4*gib)}}, []string{"a"}, []string{"reschedule"}},
	}
	for _, tc := range cases {
		p, err := New().Failover.PlanEvacuation(context.Background(), tc.req)
		if err != nil || len(p.Steps) != len(tc.order) {
			t.Fatalf("%s: %+v %v", tc.name, p, err)
		}
		for i, s := range p.Steps {
			if s.Name != tc.order[i] || s.Class != tc.classes[i] {
				t.Errorf("%s: step %d is %s/%s want %s/%s", tc.name, i, s.Name, s.Class, tc.order[i], tc.classes[i])
			}
		}
	}
}

// A 1.0 engine caller sends no priority, needs or targets: the plan is the old classification.
func TestPlanEvacuationProtocol10RequestKeepsOldBehaviour(t *testing.T) {
	req := api.EvacRequest{NodeID: "x", Resources: []api.EvacResource{
		{Kind: "app", Name: "web"}, {Kind: "app", Name: "files", Volumes: []string{"v"}}, {Kind: "database", Name: "db"}}}
	p, err := New().Failover.PlanEvacuation(context.Background(), req)
	if err != nil || len(p.Steps) != 3 {
		t.Fatalf("%+v %v", p, err)
	}
	want := []string{"reschedule", "needs_decision", "needs_decision"}
	for i, s := range p.Steps {
		if s.Name != req.Resources[i].Name || s.Class != want[i] {
			t.Errorf("step %d: %+v", i, s)
		}
	}
}

func TestPlanDrainFillsOrderAndReasons(t *testing.T) {
	place := api.PlaceRequest{Exclude: "x", Candidates: []api.Candidate{target("n1", 0)}}
	full := api.PlaceRequest{Exclude: "x", Needs: api.PlaceResources{MemoryBytes: 9 * gib}, Candidates: []api.Candidate{target("n1", 0)}}
	p, err := New().Failover.PlanDrain(context.Background(), api.DrainRequest{NodeID: "x", Items: []api.DrainItem{
		{Kind: "app", Name: "ok", Place: place}, {Kind: "app", Name: "big", Place: full}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Order) != 2 || p.Order[0] != "app/ok" || p.Order[1] != "app/big" || len(p.Reasons) != 2 {
		t.Fatalf("order %v reasons %v", p.Order, p.Reasons)
	}
	if p.Reasons[0] != "placed on n1" || p.Reasons[1] == "" || !p.Steps[1].Blocked {
		t.Fatalf("reasons %v steps %+v", p.Reasons, p.Steps)
	}
}
