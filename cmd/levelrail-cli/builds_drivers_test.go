package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestBuildsDriversTableShowsCapabilitiesAndSkips(t *testing.T) {
	rs := apiclient.BuildRunners{Driver: "buildkit", PickReason: "least loaded runner, edge", Runners: []apiclient.BuildRunner{
		{Name: "edge", Elastic: true, Picked: true, DriverCapabilities: []apiclient.BuildRunnerDriver{
			{Name: "buildkit", Capabilities: apiclient.DeployDriverCapabilities{StageEvents: true, Rootless: true}},
		}},
		{Name: "old", DriverSkip: "does not offer the requested build driver ko", DriverCapabilities: []apiclient.BuildRunnerDriver{{Name: "buildkit"}}},
	}}
	var out bytes.Buffer
	printBuildDrivers(&out, rs)
	got := out.String()
	for _, want := range []string{"Control plane driver: buildkit", "stage events, rootless", "elastic; picked", "skipped: does not offer"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}
