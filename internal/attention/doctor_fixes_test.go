package attention

import (
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestOneStepFix(t *testing.T) {
	fix := func(risk, kind string) []apiclient.Fix {
		return []apiclient.Fix{{ID: "f", CheckID: "c", Kind: kind, Risk: risk}}
	}
	tests := []struct {
		name  string
		fixes []apiclient.Fix
		check string
		want  bool
	}{
		{"safe", fix("safe", "auto"), "c", true},
		{"deleting, still offered one at a time", fix(RiskDeletes, "auto"), "c", true},
		{"guided", fix("safe", "guided"), "c", false},
		{"exposes", fix("exposes", "auto"), "c", false},
		{"other check", fix("safe", "auto"), "d", false},
		{"no code", fix("safe", "auto"), "", false},
		{"none", nil, "c", false},
	}
	for _, tc := range tests {
		if _, ok := OneStepFix(tc.fixes, tc.check); ok != tc.want {
			t.Errorf("%s: ok = %v, want %v", tc.name, ok, tc.want)
		}
	}
}
