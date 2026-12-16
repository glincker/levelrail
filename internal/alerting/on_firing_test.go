package alerting

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/telemetry"
)

func TestOnFiringCalledOnTransitionOnly(t *testing.T) {
	rules := newFakeRuleStore(Rule{ID: "r1", Kind: KindThreshold, ResourceID: "service:web",
		Metric: "cpu_percent", Comparator: GreaterThan, Threshold: 80, Enabled: true})
	metrics := &fakeMetricsSource{samples: []telemetry.Sample{{Timestamp: time.Now(), Value: 95}}}
	engine := newTestEngine(rules, metrics, nil, nil, &spyNotifier{})
	var fired []string
	engine.SetOnFiring(func(_ context.Context, r Rule) { fired = append(fired, r.ID) })
	tick := func(value float64) {
		metrics.samples[0].Value = value
		if err := engine.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	tick(95)
	tick(95)
	tick(10)
	if len(fired) != 1 || fired[0] != "r1" {
		t.Fatalf("fired = %v, want one call for r1", fired)
	}
}
