package diagnose

import (
	"strings"
	"testing"
)

func TestForCondition(t *testing.T) {
	for reason, want := range conditionCauses {
		got := ForCondition(reason, "ignored")
		if got != want || got.Cause == "" || got.FixLabel == "" || got.FixTarget == "" {
			t.Errorf("%s: got %+v", reason, got)
		}
	}
	long := strings.Repeat("x", maxBriefLen+10)
	tests := []struct{ name, reason, message, cause string }{
		{"unknown with message", "Weird", "boom happened\nsecond line", "Weird: boom happened"},
		{"unknown without message", "Weird", "", "Weird"},
		{"long message", "Weird", long, "Weird: " + long[:maxBriefLen] + "..."},
		{"nothing", "", "", "a condition is failing"},
	}
	for _, tc := range tests {
		got := ForCondition(tc.reason, tc.message)
		if got.Cause != tc.cause || got.FixTarget != TargetOverview {
			t.Errorf("%s: got %+v, want cause %q", tc.name, got, tc.cause)
		}
	}
}
