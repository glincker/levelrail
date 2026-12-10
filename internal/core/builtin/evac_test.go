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

func TestPlanEvacuationKeepsInputOrder(t *testing.T) {
	req := api.EvacRequest{NodeID: "x", Targets: []api.Candidate{target("n1", 0)}, Resources: []api.EvacResource{
		web("low", 1, 2*gib), web("high", 9, 0), {Kind: "database", Name: "db", Priority: 3}}}
	p, err := New().Failover.PlanEvacuation(context.Background(), req)
	if err != nil || len(p.Steps) != 3 {
		t.Fatalf("%+v %v", p, err)
	}
	want := []string{"reschedule", "reschedule", "needs_decision"}
	for i, s := range p.Steps {
		if s.Name != req.Resources[i].Name || s.Class != want[i] {
			t.Errorf("step %d: %+v", i, s)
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
