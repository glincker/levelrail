package policy

import (
	"testing"
	"time"
)

func TestEvaluateRequireRehearsal(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	state := func(last time.Time, unknown string) *BackupState {
		return &BackupState{Rehearsal: &RehearsalState{Now: now, WindowHours: 24, Unknown: unknown,
			Databases: []BackupResource{{Name: "main", LastSuccess: last}}}}
	}
	for _, tc := range []struct {
		name   string
		rule   Rule
		backup *BackupState
		block  bool
	}{
		{name: "off with nothing known", rule: Rule{Mode: ModeOff}},
		{name: "no check ran", rule: Rule{Mode: ModeEnforce}, block: true},
		{name: "rehearsal state missing", rule: Rule{Mode: ModeEnforce}, backup: &BackupState{}, block: true},
		{name: "unknown", rule: Rule{Mode: ModeEnforce}, backup: state(now, "read failed"), block: true},
		{name: "never", rule: Rule{Mode: ModeEnforce}, backup: state(time.Time{}, ""), block: true},
		{name: "recent", rule: Rule{Mode: ModeEnforce}, backup: state(now.Add(-time.Hour), "")},
		{name: "stale", rule: Rule{Mode: ModeEnforce}, backup: state(now.Add(-48*time.Hour), ""), block: true},
		{name: "limit widens", rule: Rule{Mode: ModeEnforce, Limit: 72}, backup: state(now.Add(-48*time.Hour), "")},
		{name: "no database", rule: Rule{Mode: ModeEnforce}, backup: &BackupState{Rehearsal: &RehearsalState{Now: now, WindowHours: 24}}},
		{name: "warn does not block", rule: Rule{Mode: ModeWarn}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			vs := Evaluate(Set{RuleRequireRehearsal: tc.rule}, Subject{Backup: tc.backup})
			if got := len(Blocking(vs)) > 0; got != tc.block {
				t.Fatalf("blocked = %v, want %v: %+v", got, tc.block, vs)
			}
		})
	}
}
