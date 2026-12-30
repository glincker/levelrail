package macosrt

import (
	"errors"
	"strings"
	"testing"
)

func TestReadinessReadsSettings(t *testing.T) {
	got := Readiness(ReadinessDeps{
		GOOS: "darwin", Home: "/Users/x",
		Output: func(name string, _ ...string) (string, error) {
			switch name {
			case "pmset":
				return " sleep                1 (sleep prevented by x)\n autorestart          1\n", nil
			case "fdesetup":
				return "FileVault is On.\n", nil
			}
			return "", errors.New("unset")
		},
		Exists: func(string) bool { return false },
	})
	want := []string{StatusWarn, StatusOK, StatusWarn, StatusWarn, StatusWarn}
	for i, r := range got {
		if r.Status != want[i] {
			t.Fatalf("%s = %s, want %s", r.Code, r.Status, want[i])
		}
	}
	if len(got) != len(want) {
		t.Fatalf("got %d checks", len(got))
	}
}

func TestReadinessPerVersionAndVMJob(t *testing.T) {
	tests := []struct {
		name, version, arm string
		ssh, job           bool
	}{
		{"old apple silicon", "15.6", "1", false, false},
		{"new apple silicon", "26.0", "1", true, true},
		{"new intel", "26.0", "", false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Readiness(ReadinessDeps{
				GOOS: "darwin", Home: "/Users/x", VMJob: "a.vm-autostart", VMJobFix: "app vm autostart on",
				Output: func(name string, _ ...string) (string, error) {
					return map[string]string{"fdesetup": "FileVault is On.", "sw_vers": tt.version, "sysctl": tt.arm}[name], nil
				},
				Exists: func(string) bool { return tt.job },
			})
			if ssh := strings.Contains(got[0].Fix, "Remote Login"); ssh != tt.ssh {
				t.Errorf("filevault fix %q", got[0].Fix)
			}
			if unit := got[len(got)-1]; (unit.Status == StatusOK) != tt.job {
				t.Errorf("start check %+v", unit)
			}
		})
	}
}
