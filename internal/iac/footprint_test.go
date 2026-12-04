package iac

import (
	"testing"

	"github.com/glincker/levelrail/internal/costestimate"
	"github.com/glincker/levelrail/internal/placement"
	"github.com/glincker/levelrail/internal/store"
)

func estimateNode(cpuMilli, mem int64) placement.Candidate {
	return placement.Candidate{ID: "n1", Name: "box-one", Online: true, Schedulable: true,
		Capacity: placement.Capacity{CPUMilli: placement.Measured(cpuMilli), MemoryBytes: placement.Measured(mem), DiskTotalBytes: placement.Measured(100 << 30), DiskFreeBytes: placement.Measured(90 << 30)}}
}

func footprintFixture(unsized bool) (*State, []*Resource, Plan) {
	st := &State{apps: map[string]*liveApp{"api": {wire: wireApp{Replicas: 1, Resources: &store.ServiceResources{NanoCPUs: 1e9, MemoryBytes: 1 << 30}}}}}
	res := []*Resource{{Kind: KindApp, Name: "api", Fields: map[string]any{"replicas": 3}}}
	p := Plan{Changes: []Change{{Kind: KindApp, Name: "api", Action: ActionUpdate}}}
	if unsized {
		res = append(res, &Resource{Kind: KindApp, Name: "web", Fields: map[string]any{"replicas": 1}})
		p.Changes = append(p.Changes, Change{Kind: KindApp, Name: "web", Action: ActionCreate})
	}
	return st, res, p
}

func priced(in EstimateInput, table costestimate.RateTable) EstimateInput {
	for _, p := range table.Providers {
		in.Providers = append(in.Providers, ProviderDelta{Key: p.Key, Label: p.Label})
	}
	in.Price = func(app string, nanoCPUs, memoryBytes int64) []float64 {
		var out []float64
		for _, p := range costestimate.Estimate(costestimate.Input{ServiceName: app, DeclaredNanoCPUs: nanoCPUs, DeclaredMemoryBytes: memoryBytes}, table).Providers {
			out = append(out, p.TotalUSD)
		}
		return out
	}
	return in
}

func TestPlanEstimate(t *testing.T) {
	table := costestimate.DefaultRateTable()
	cases := []struct {
		name    string
		unsized bool
		cands   []placement.Candidate
		details bool
		verdict string
	}{
		{"fits", false, []placement.Candidate{estimateNode(8000, 16<<30)}, true, VerdictFits},
		{"short", false, []placement.Candidate{estimateNode(1500, 16<<30)}, true, VerdictShort},
		{"unsized never fits", true, []placement.Candidate{estimateNode(8000, 16<<30)}, false, VerdictUnknown},
		{"no nodes", false, nil, false, VerdictUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st, res, p := footprintFixture(tc.unsized)
			e := EstimatePlan(PlanFootprint(st, res, p), priced(EstimateInput{Nodes: tc.cands, NodeDetails: tc.details}, table))
			if e.Capacity.Verdict != tc.verdict {
				t.Fatalf("verdict = %q (%s), want %q", e.Capacity.Verdict, e.Capacity.Message, tc.verdict)
			}
			if len(e.Cost) != len(table.Providers) || e.Cost[0].DeltaUSD != 16 {
				t.Fatalf("cost = %+v, want delta 16", e.Cost)
			}
			if tc.unsized && (len(e.Unsized) != 1 || e.Unsized[0] != "web") {
				t.Fatalf("unsized = %v", e.Unsized)
			}
			if !tc.details && len(e.Capacity.Nodes) != 0 {
				t.Fatalf("node details leaked: %v", e.Capacity.Nodes)
			}
		})
	}
}
