package policy

import (
	"strings"
	"testing"
	"time"
)

func TestRequireRecentBackupRule(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	set := Set{RuleRequireBackup: {Mode: ModeEnforce}}
	cases := []struct {
		name  string
		state *BackupState
		set   Set
		fails bool
	}{
		{"no check ran", nil, set, false},
		{"no data", &BackupState{WindowHours: 24, Now: now}, set, false},
		{"data and no backup", &BackupState{WindowHours: 24, Now: now, Resources: []BackupResource{{Name: "volume data"}}}, set, true},
		{"failed backup only is a zero time", &BackupState{WindowHours: 24, Now: now, Resources: []BackupResource{{Name: "volume data"}}}, set, true},
		{"old backup", &BackupState{WindowHours: 24, Now: now, Resources: []BackupResource{{Name: "volume data", LastSuccess: now.Add(-48 * time.Hour)}}}, set, true},
		{"recent backup", &BackupState{WindowHours: 24, Now: now, Resources: []BackupResource{{Name: "volume data", LastSuccess: now.Add(-2 * time.Hour)}}}, set, false},
		{"rule limit overrides the default window", &BackupState{WindowHours: 24, Now: now, Resources: []BackupResource{{Name: "volume data", LastSuccess: now.Add(-2 * time.Hour)}}}, Set{RuleRequireBackup: {Mode: ModeEnforce, Limit: 1}}, true},
		{"one of two stale", &BackupState{WindowHours: 24, Now: now, Resources: []BackupResource{{Name: "volume a", LastSuccess: now}, {Name: "database db"}}}, set, true},
		{"off", &BackupState{WindowHours: 24, Now: now, Resources: []BackupResource{{Name: "volume data"}}}, Set{RuleRequireBackup: {Mode: ModeOff}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vs := Evaluate(tc.set, Subject{Backup: tc.state})
			if (len(vs) > 0) != tc.fails {
				t.Fatalf("violations = %+v, fails want %v", vs, tc.fails)
			}
			if tc.fails {
				v := vs[0]
				if v.Code != CodeBackupRequired || !v.Blocks() || !strings.Contains(v.NextAction, "Create a backup") {
					t.Fatalf("violation = %+v", v)
				}
			}
		})
	}
}

func TestRequireRecentBackupValidate(t *testing.T) {
	if err := Validate(Set{RuleRequireBackup: {Mode: ModeEnforce}}); err != nil {
		t.Fatal(err)
	}
	if err := Validate(Set{RuleRequireBackup: {Mode: ModeEnforce, Limit: -1}}); err == nil {
		t.Fatal("negative limit accepted")
	}
}
