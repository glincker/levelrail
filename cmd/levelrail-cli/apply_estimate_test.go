package main

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/iac"
)

func TestPrintPlanEstimate(t *testing.T) {
	var b strings.Builder
	printPlanEstimate(&b, &iac.PlanEstimate{
		Cost:     []iac.ProviderDelta{{Label: "VM", BeforeUSD: 4, AfterUSD: 20, DeltaUSD: 16}},
		Unsized:  []string{"web"},
		Capacity: iac.CapacityCheck{Verdict: iac.VerdictShort, Message: "not enough free capacity for: api"},
	})
	for _, want := range []string{"VM: +16.00 USD", "warning: capacity: does not fit", "no CPU and memory limits): web"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("missing %q in:\n%s", want, b.String())
		}
	}
	printPlanEstimate(&b, nil)
}
