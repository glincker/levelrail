package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// The end-to-end run builds and boots a real control plane, so it is opt-in.
func TestSmallProfileEndToEnd(t *testing.T) {
	if testing.Short() || os.Getenv("LEVELRAIL_STRESS_E2E") != "1" {
		t.Skip("set LEVELRAIL_STRESS_E2E=1 to run the end-to-end stress test")
	}
	report := filepath.Join(t.TempDir(), "report.json")
	var out, errb bytes.Buffer
	code := realMain([]string{"-profile", "../../test/stress/profiles/small.yaml", "-repo", "../..", "-duration", "20s", "-report", report}, &out, &errb)
	t.Log(out.String())
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if _, err := os.Stat(report); err != nil {
		t.Fatal(err)
	}
}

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
