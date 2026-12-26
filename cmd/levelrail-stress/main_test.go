package main

import (
	"testing"
)

func TestParseBudgetsAndJudge(t *testing.T) {
	b, err := parseBudgets("# note\n\ncp_apps_list_p95_ms 100\ncp_system_status_p95_ms 50.5 # trailing\n")
	if err != nil || b["cp_apps_list_p95_ms"] != 100 || b["cp_system_status_p95_ms"] != 50.5 {
		t.Fatalf("parse: %v %v", b, err)
	}
	if _, err := parseBudgets("bad\n"); err == nil {
		t.Fatal("want error for a line without a value")
	}
	r := &Report{Pass: true, Endpoints: []EndpointStat{{Endpoint: "BUDGET apps list", P95Ms: 120}, {Endpoint: "BUDGET system status", P95Ms: 10}}}
	judgeBudgets(r, b)
	if r.Pass || len(r.Checks) != 2 || r.Checks[0].Pass || !r.Checks[1].Pass {
		t.Fatalf("judge: %+v", r)
	}
}
