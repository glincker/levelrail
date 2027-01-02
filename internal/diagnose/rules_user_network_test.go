package diagnose

import (
	"slices"
	"strings"
	"testing"
)

func TestUserNetworkRefused(t *testing.T) {
	const refusal = "networks.lan: docker: network refused: subnet 172.28.5.0/24 overlaps another network, pick another subnet"
	in := Input{Conditions: []ConditionInput{{Type: "Ready", Status: "False", Reason: "EnsureNetworkFailed", Message: refusal}}}
	causes := Analyze(in)
	if got := codes(causes); !slices.Equal(got, []string{CauseNetworkRefused}) {
		t.Fatalf("causes = %v", got)
	}
	c := causes[0]
	if !strings.Contains(c.Explanation, refusal) || len(c.Fixes) != 1 || c.Fixes[0].Kind != FixManual {
		t.Fatalf("cause = %+v", c)
	}
	in.Conditions[0].Status = "True"
	if got := Analyze(in); len(got) != 0 {
		t.Fatalf("recovered condition still reported: %+v", got)
	}
}

// A stale network condition must not hide why the current release failed.
func TestUserNetworkRefusedRanksBelowBuildAndOOM(t *testing.T) {
	refused := []ConditionInput{{Type: "Ready", Status: "False", Reason: "EnsureNetworkFailed", Message: "networks.lan: network refused: subnet overlaps"}}
	tests := []struct {
		name string
		in   Input
		want string
	}{
		{"build out of memory", Input{Facts: Facts{BuildFailed: true}, RecentLogLines: logs(`process "/bin/sh -c npm run build" did not complete successfully: exit code: 137`)}, CauseBuildOOM},
		{"container out of memory", Input{Facts: Facts{OOMKilled: true}}, CauseOOMKilled},
		{"build step failed", Input{Facts: Facts{BuildFailed: true}, RecentLogLines: logs(`process "/bin/sh -c make" did not complete successfully: exit code: 2`)}, CauseBuildStepFailed},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.in.Conditions = refused
			got := codes(Analyze(tc.in))
			if len(got) < 2 || got[0] != tc.want || !slices.Contains(got, CauseNetworkRefused) {
				t.Fatalf("causes = %v, want %s first and %s after it", got, tc.want, CauseNetworkRefused)
			}
		})
	}
}
