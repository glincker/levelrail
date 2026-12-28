package store

import (
	"strings"
	"testing"
)

func TestDeploymentRefSQL(t *testing.T) {
	tests := []struct {
		ref            string
		wantPR, wantSH bool
	}{
		{ref: "abc1234", wantSH: true},
		{ref: "#12", wantPR: true},
		{ref: "1234", wantPR: true, wantSH: true},
		{ref: "feature/login"},
	}
	for _, tt := range tests {
		got, args := deploymentRefSQL(tt.ref)
		if strings.Contains(got, "pv.pr_number") != tt.wantPR || strings.Contains(got, "d.commit_sha LIKE") != tt.wantSH {
			t.Errorf("deploymentRefSQL(%q) = %s", tt.ref, got)
		}
		if strings.Count(got, "?") != len(args) {
			t.Errorf("deploymentRefSQL(%q): %d placeholders, %d args", tt.ref, strings.Count(got, "?"), len(args))
		}
	}
}
