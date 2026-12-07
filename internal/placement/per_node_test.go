package placement

import (
	"slices"
	"testing"
)

func TestPlanPerNode(t *testing.T) {
	a, b, c := capNode("a", 0), capNode("b", 0), capNode("c", 0)
	all := []Candidate{c, a, b}

	if got := PlanPerNode(all, Request{}, nil, "keep"); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Fatalf("one replica per node, sorted: %v", got)
	}

	// A node that joins gets a replica on the next plan.
	joined := append(slices.Clone(all), capNode("d", 0))
	if got := PlanPerNode(joined, Request{}, []string{"a", "b", "c"}, "keep"); !slices.Equal(got, []string{"a", "b", "c", "d"}) {
		t.Fatalf("joined node must be planned: %v", got)
	}

	// Cordon: keep holds the replica, evict drops it.
	cordoned := capNode("b", 0)
	cordoned.Schedulable = false
	cands := []Candidate{a, cordoned, c}
	if got := PlanPerNode(cands, Request{}, []string{"a", "b", "c"}, "keep"); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Fatalf("keep must hold a cordoned node: %v", got)
	}
	if got := PlanPerNode(cands, Request{}, []string{"a", "b", "c"}, "evict"); !slices.Equal(got, []string{"a", "c"}) {
		t.Fatalf("evict must drop a cordoned node: %v", got)
	}
	// A cordoned node that holds nothing never gains one.
	if got := PlanPerNode(cands, Request{}, []string{"a", "c"}, "keep"); !slices.Equal(got, []string{"a", "c"}) {
		t.Fatalf("cordoned node without a replica stays empty: %v", got)
	}

	// Taints: NoSchedule is held under keep, NoExecute and offline are not, a toleration admits the node.
	noSched, noExec, off := capNode("b", 0), capNode("b", 0), capNode("b", 0)
	noSched.Taints = []Taint{{Key: "gpu", Effect: EffectNoSchedule}}
	noExec.Taints = []Taint{{Key: "gpu", Effect: EffectNoExecute}}
	off.Online = false
	cur := []string{"a", "b", "c"}
	if got := PlanPerNode([]Candidate{a, noSched, c}, Request{}, cur, "keep"); !slices.Equal(got, cur) {
		t.Fatalf("NoSchedule taint keeps the held replica: %v", got)
	}
	if got := PlanPerNode([]Candidate{a, noSched, c}, Request{}, []string{"a", "c"}, "keep"); !slices.Equal(got, []string{"a", "c"}) {
		t.Fatalf("untolerated taint blocks a new replica: %v", got)
	}
	if got := PlanPerNode([]Candidate{a, noExec, c}, Request{}, cur, "keep"); !slices.Equal(got, []string{"a", "c"}) {
		t.Fatalf("NoExecute taint evicts: %v", got)
	}
	if got := PlanPerNode([]Candidate{a, off, c}, Request{}, cur, "keep"); !slices.Equal(got, []string{"a", "c"}) {
		t.Fatalf("offline node loses its replica: %v", got)
	}
	tol := Request{Tolerations: []Toleration{{Key: "gpu", Operator: TolerationExists}}}
	if got := PlanPerNode([]Candidate{a, noSched, c}, tol, []string{"a", "c"}, "keep"); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Fatalf("tolerated taint admits the node: %v", got)
	}
}
