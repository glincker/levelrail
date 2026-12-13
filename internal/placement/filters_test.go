package placement

import "testing"

func TestVerdictsListEveryFailingFilter(t *testing.T) {
	c := Candidate{ID: "n1", Online: false, Schedulable: false}
	req := Request{}
	var failed []string
	for _, v := range Verdicts(c, req) {
		if !v.Pass {
			failed = append(failed, v.Filter)
		}
	}
	if len(failed) != 2 || failed[0] != "schedulable" || failed[1] != "online" {
		t.Fatalf("failed filters %v", failed)
	}
	if got := Filter(c, req); got != "cordoned" {
		t.Fatalf("Filter must keep the first reason, got %q", got)
	}
}

func TestEvaluateReportsAllFailedFilters(t *testing.T) {
	e := Evaluate(Candidate{ID: "n1"}, Request{})
	if e.Eligible || len(e.FailedFilters) != 2 {
		t.Fatalf("want 2 failed filters, got %+v", e.FailedFilters)
	}
}
