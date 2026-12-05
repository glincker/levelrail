package hostdiag

import (
	"strings"
	"testing"
)

func TestHardeningPlan(t *testing.T) {
	r := HardeningReport{Family: FamilyDebian, DropIn: true, Checks: []HardeningCheck{
		{ID: CheckSSHPassword, Status: HardeningFail},
		{ID: CheckSSHRoot, Status: HardeningPass},
		{ID: CheckSecurityUpdates, Status: HardeningPass},
	}}
	p := PlanHardening(r)
	if !p.LockoutRisk || p.Warning == "" || p.Steps[0].ID != "ssh_verify_key" {
		t.Fatalf("plan = %+v", p)
	}
	for _, s := range p.Steps {
		if strings.Contains(strings.Join(s.Commands, " "), "PermitRootLogin ") {
			t.Errorf("passing root check must not be changed: %v", s.Commands)
		}
	}
	for i := range r.Checks {
		r.Checks[i].Status = HardeningPass
	}
	if p := PlanHardening(r); p.LockoutRisk || len(p.Steps) != 0 {
		t.Errorf("clean plan = %+v", p)
	}
}
