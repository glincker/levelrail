package main

import (
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestPrintRehydrateOutcome(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC)
	var b strings.Builder
	printRehydrateOutcome(&b, &apiclient.RehydrateOutcome{Final: true, Recovered: 1, Unknown: 1, Items: []apiclient.RehydrateOutcomeItem{
		{ID: "database/a", Result: "recovered", DataAsOf: &at},
		{ID: "volume/web/data", Result: "unknown", Reason: "volume_has_data"},
	}})
	for _, want := range []string{"database/a, data as of 2026-08-01T10:00:00Z", "unknown        volume/web/data (volume has data)", "contents were not checked"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("output missing %q:\n%s", want, b.String())
		}
	}
}
