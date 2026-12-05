package main

import (
	"bytes"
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
