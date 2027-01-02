package alerting

import (
	"context"
	"testing"
	"time"
)

func TestEvaluateDeployFailedScopedToOneApp(t *testing.T) {
	now := time.Now()
	tr := NewDeployOutcomeTracker()
	tr.Record(DeployOutcome{AppName: "web"}, now)
	for resource, want := range map[string]bool{"service:api": false, "service:web": true, DefaultRuleResource: true} {
		got, _, err := EvaluateDeployFailed(context.Background(), tr, Rule{Kind: KindDeployFailed, ResourceID: resource}, now)
		if err != nil || got.Firing != want {
			t.Errorf("%s: firing = %v, %v, want %v", resource, got.Firing, err, want)
		}
	}
}
