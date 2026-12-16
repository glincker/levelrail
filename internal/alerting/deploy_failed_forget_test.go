package alerting

import (
	"testing"
	"time"
)

func TestDeployFailedForgetsDeletedApp(t *testing.T) {
	d := (&DeployDispatcher{}).WithOutcomeTracker(NewDeployOutcomeTracker())
	d.outcomes.Record(DeployOutcome{AppName: "web", Image: "web:1"}, time.Now())
	d.ForgetApp("web")
	if got := d.outcomes.RecentDeployFailures(time.Time{}); len(got) != 0 {
		t.Fatalf("failures = %+v, want none after the app is deleted", got)
	}
}
