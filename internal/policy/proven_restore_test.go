package policy

import (
	"testing"
	"time"
)

func TestRequireProvenRestoreRule(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	set := Set{RuleProvenRestore: {Mode: ModeEnforce}}
	proofs := func(at time.Time) *BackupState {
		return &BackupState{ProofWindowHours: 168, Now: now, Proofs: []BackupResource{{Name: "volume data", LastSuccess: at}}}
	}
	cases := []struct {
		name  string
		state *BackupState
		set   Set
		fails bool
	}{
		{"no check ran", nil, set, false},
		{"no data", &BackupState{ProofWindowHours: 168, Now: now}, set, false},
		{"never drilled", proofs(time.Time{}), set, true},
		{"old pass", proofs(now.Add(-200 * time.Hour)), set, true},
		{"recent pass", proofs(now.Add(-2 * time.Hour)), set, false},
		{"rule limit overrides the window", proofs(now.Add(-2 * time.Hour)), Set{RuleProvenRestore: {Mode: ModeEnforce, Limit: 1}}, true},
		{"off", proofs(time.Time{}), Set{RuleProvenRestore: {Mode: ModeOff}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vs := Evaluate(tc.set, Subject{Backup: tc.state})
			if got := len(vs) > 0; got != tc.fails {
				t.Fatalf("violations = %v, want fail %v", vs, tc.fails)
			}
			if tc.fails && vs[0].Code != CodeProvenRestore {
				t.Fatalf("code = %q", vs[0].Code)
			}
		})
	}
}
