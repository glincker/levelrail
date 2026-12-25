package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestBuildGuardrailsPrintsCapacityAndReasons(t *testing.T) {
	g := apiclient.BuildGuardrails{Level: "danger", Nodes: []apiclient.BuildGuardrailNode{{
		Name: "control plane", Local: true, Tier: "small", Known: true, Level: "danger", Enforcement: "not_enforced",
		Capacity: apiclient.BuildGuardrailCapacity{CPUs: 2, RAMMB: 4096, PoolMB: 2253},
		Findings: []apiclient.BuildGuardrailFinding{{Field: "memory_mb", Level: "danger", Message: "build memory has no limit"}},
	}}}
	var out bytes.Buffer
	printBuildGuardrails(&out, g)
	for _, want := range []string{"overall: danger", "control plane", "small", "not_enforced", "memory_mb", "unlimited", "build memory has no limit"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in:\n%s", want, out.String())
		}
	}
}

func guardrailTestNodes() []apiclient.BuildGuardrailNode {
	unsafe := []apiclient.BuildGuardrailFinding{
		{Field: "memory_mb", Level: "danger", Message: "build memory has no limit"},
		{Field: "cpu_millis", Level: "custom", Message: "changed from the default"},
	}
	node := func(name string, known, exhausted bool, memMB int) apiclient.BuildGuardrailNode {
		return apiclient.BuildGuardrailNode{Name: name, Known: known, Level: "danger", Enforcement: "available", Findings: unsafe,
			Effective: apiclient.BuildGuardrailEffective{MaxConcurrent: 1, CPUMillis: 900, TimeoutSeconds: 600},
			Envelope:  apiclient.BuildGuardrailEnvelope{MaxConcurrent: 1, MemoryMB: memMB, CPUMillis: 1000, TimeoutSeconds: 900, Exhausted: exhausted}}
	}
	return []apiclient.BuildGuardrailNode{
		node("alpha", true, false, 4000), node("beta", true, false, 1500),
		node("gamma", false, false, 0), node("delta", true, true, 100),
	}
}

func TestPlanGuardrailFix(t *testing.T) {
	nodes := guardrailTestNodes()
	plan := planGuardrailFix(nodes)
	want := []guardrailChange{{Field: "memory_mb", From: 0, To: 1500, Server: "beta"}}
	if !reflect.DeepEqual(plan.Changes, want) {
		t.Errorf("changes = %+v, want %+v", plan.Changes, want)
	}
	if len(plan.Skipped) != 2 {
		t.Errorf("skipped = %+v, want gamma and delta", plan.Skipped)
	}
	if got := planGuardrailFix(nodes[2:]).Changes; len(got) != 0 {
		t.Errorf("unknown and full servers gave %+v, want no change", got)
	}
	nodes[0].Effective.MemoryMB = 1000
	if got := planGuardrailFix(nodes[:1]).Changes; len(got) != 0 {
		t.Errorf("a lower limit was raised: %+v", got)
	}
}

func TestBuildsGuardrailsFixSavesOnlyWithYes(t *testing.T) {
	var puts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/build-guardrails":
			_ = json.NewEncoder(w).Encode(apiclient.BuildGuardrails{Level: "danger", Nodes: guardrailTestNodes()})
		case "PUT /api/v1/build-limits":
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("read body: %v", err)
			}
			puts = append(puts, strings.TrimSpace(string(body)))
			_ = json.NewEncoder(w).Encode(apiclient.BuildLimits{Effective: apiclient.BuildLimitValues{MemoryMB: 1500}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	out, _ := runCLIExpectOK(t, []string{"builds", "guardrails", "--fix", "--api-url", srv.URL})
	if len(puts) != 0 {
		t.Fatalf("preview sent %v", puts)
	}
	for _, want := range []string{"unlimited", "1500 MiB", "beta", "gamma (size unknown)", "preview only"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}

	out, _ = runCLIExpectOK(t, []string{"builds", "guardrails", "--fix", "--yes", "--json", "--api-url", srv.URL})
	if want := []string{`{"memory_mb":1500}`}; !reflect.DeepEqual(puts, want) {
		t.Errorf("puts = %v, want %v", puts, want)
	}
	var got guardrailFix
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, out)
	}
	if !got.Applied || len(got.Changes) != 1 {
		t.Errorf("result = %+v, want applied with one change", got)
	}

	if _, code := runCLICode([]string{"builds", "guardrails", "--yes", "--api-url", srv.URL}); code != exitValidation {
		t.Errorf("--yes without --fix: exit = %d, want %d", code, exitValidation)
	}
}
