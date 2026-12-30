package core

import "testing"

func TestRecoveryReadiness(t *testing.T) {
	for _, c := range []struct {
		facts RecoveryFacts
		want  string
	}{
		{RecoveryFacts{}, RecoveryOff},
		{RecoveryFacts{Enabled: true, Behind: true, DrillPassed: true, EscrowStored: true}, RecoveryStale},
		{RecoveryFacts{Enabled: true, EscrowStored: true}, RecoveryUnproven},
		{RecoveryFacts{Enabled: true, DrillPassed: true}, RecoveryUnproven},
		{RecoveryFacts{Enabled: true, DrillPassed: true, EscrowStored: true}, RecoveryReady},
	} {
		if got := Recovery().Readiness(c.facts); got != c.want {
			t.Errorf("Readiness(%+v) = %q, want %q", c.facts, got, c.want)
		}
	}
}
