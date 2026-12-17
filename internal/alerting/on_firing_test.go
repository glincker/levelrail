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

func TestOnFiringOffTickDoesNotBlock(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan string, 4)
	hook := OffTick(ctx, 1, func(context.Context) time.Duration { return 50 * time.Millisecond }, func(c context.Context, r Rule) {
		started <- r.ID
		if r.ID == "panics" {
			panic("boom")
		}
		<-c.Done()
	}, nil)
	wait := func(want string) {
		select {
		case got := <-started:
			if got != want {
				t.Fatalf("started %q, want %q", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("hook for %q never ran", want)
		}
	}
	// A panic and a slow call must leave the worker alive.
	hook(ctx, Rule{ID: "panics"})
	wait("panics")
	rules := newFakeRuleStore(Rule{ID: "slow", Kind: KindThreshold, ResourceID: "service:web",
		Metric: "cpu_percent", Comparator: GreaterThan, Threshold: 80, Enabled: true})
	metrics := &fakeMetricsSource{samples: []telemetry.Sample{{Timestamp: time.Now(), Value: 95}}}
	engine := newTestEngine(rules, metrics, nil, nil, &spyNotifier{})
	engine.SetOnFiring(hook)
	if err := engine.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	wait("slow")
	// One waits, the rest are dropped without blocking the caller.
	for _, id := range []string{"next", "dropped", "dropped"} {
		hook(ctx, Rule{ID: id})
	}
	wait("next")
}
