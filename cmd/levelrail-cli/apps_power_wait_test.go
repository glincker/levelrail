package main

import (
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestAppPowerState(t *testing.T) {
	ready := func(status, reason string) []apiclient.ConditionResource {
		return []apiclient.ConditionResource{{Type: "Ready", Status: status, Reason: reason}}
	}
	tests := []struct {
		name       string
		conditions []apiclient.ConditionResource
		stopping   bool
		want       string
	}{
		{"running", ready("True", "Deployed"), false, "succeeded"},
		{"crash loop", ready("False", "CrashLoopBackOff"), false, "failed"},
		{"still stopped after start", ready("Unknown", "Suspended"), false, "waiting on Suspended"},
		{"stopped", ready("Unknown", "Suspended"), true, "succeeded"},
		{"still up after stop", ready("True", "Deployed"), true, "waiting on Deployed"},
		{"no status yet", nil, false, "waiting"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := appPowerState(tc.conditions, tc.stopping); got != tc.want {
				t.Fatalf("state = %q, want %q", got, tc.want)
			}
		})
	}
}
