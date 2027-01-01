package main

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestPrintWakeAheadProof(t *testing.T) {
	saved := int64(4500)
	var out strings.Builder
	printWakeAhead(&out, apiclient.WakeAhead{
		Proof:      &apiclient.WakeAheadProof{},
		FleetProof: &apiclient.WakeAheadProof{Hits: 3, Misses: 1, ColdStartsAvoided: 3, MeasuredHits: 2, WaitSavedMs: &saved},
	})
	for _, want := range []string{
		"early wakes, this app: not enough data",
		"early wakes, all apps: 3 hit, 1 missed, 3 cold starts avoided, wait saved: 4.5s over 2 timed wakes",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output %q lacks %q", out.String(), want)
		}
	}
}
