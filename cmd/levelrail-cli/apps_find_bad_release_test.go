package main

import (
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/badrelease"
)

func TestPrintBadReleaseReport(t *testing.T) {
	rep := badrelease.Judge("web", []apiclient.BadRelease{
		{DeployID: "dep-1", Image: "img:1", From: time.Unix(0, 0), To: time.Unix(36000, 0),
			Signals: badrelease.Signals{Restarts: badrelease.NewCount(0, 10*time.Hour)}},
		{DeployID: "dep-2", Image: "img:2", From: time.Unix(36000, 0), To: time.Unix(72000, 0),
			Signals: badrelease.Signals{Unhealthy: "PostDeployErrorRate"}},
	}, badrelease.Thresholds{MinWindow: time.Hour, RatioPercent: 200})
	var out strings.Builder
	printBadReleaseReport(&out, "cli", rep)
	for _, want := range []string{"cli apps deploys rollback-to web dep-1", "no data", "correlation"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output misses %q:\n%s", want, out.String())
		}
	}
}
