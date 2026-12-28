package main

import "testing"

func TestParsePolicyRulesReadsOptionalLimits(t *testing.T) {
	got, err := parsePolicyRules([]string{"require_error_budget=enforce:20", "require_recent_backup=warn:12", "require_rehearsal=enforce"})
	if err != nil {
		t.Fatal(err)
	}
	for id, limit := range map[string]float64{"require_error_budget": 20, "require_recent_backup": 12, "require_rehearsal": 0} {
		if got[id].Limit != limit || len(got[id].Values) != 0 {
			t.Errorf("%s = %+v, want limit %g", id, got[id], limit)
		}
	}
}
