package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestPrintSqueezeReport(t *testing.T) {
	var out bytes.Buffer
	printSqueezeReport(&out, apiclient.SqueezeReport{
		HostState: "ok", ExpectedBytes: 1 << 20,
		Candidates: []apiclient.SqueezeCandidate{{App: "web", MemoryBytes: 1 << 20, ExpectedBytes: 1 << 20}},
		Skipped:    []apiclient.SqueezeSkip{{App: "db", Reason: "database"}},
	})
	for _, want := range []string{"Dry run", "web", "skipped: database"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output = %q, want %q", out.String(), want)
		}
	}
}
