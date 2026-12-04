package alerting

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/costestimate"
	"github.com/glincker/levelrail/internal/store"
)

type fakeDriftSource struct{}

func (fakeDriftSource) ListStacks(context.Context) ([]store.StackRecord, error) {
	return []store.StackRecord{{ID: "s1", Name: "shop"}, {ID: "s2", Name: "blog"}}, nil
}

func (fakeDriftSource) ListStackDrift(context.Context) ([]store.StackDrift, error) {
	return []store.StackDrift{{StackID: "s1", Status: store.StackDriftDrifted}, {StackID: "s2", Status: store.StackDriftNone}}, nil
}

type fakeDigestServices struct{}

func (fakeDigestServices) ListDesiredServices(context.Context) ([]store.DesiredService, error) {
	return []store.DesiredService{
		{Name: "api", Replicas: 2, Resources: &store.ServiceResources{NanoCPUs: 1e9, MemoryBytes: 1 << 30}},
		{Name: "web", Replicas: 1},
	}, nil
}

func TestWeeklyDigestDriftAndCost(t *testing.T) {
	src := WeeklySources{Services: fakeDigestServices{}, Drift: fakeDriftSource{}, CostLabel: costestimate.DefaultRateTable().Providers[0].Label,
		Price: func(app string, nanoCPUs, memoryBytes int64) float64 {
			return costestimate.Estimate(costestimate.Input{ServiceName: app, DeclaredNanoCPUs: nanoCPUs, DeclaredMemoryBytes: memoryBytes}, costestimate.DefaultRateTable()).Providers[0].TotalUSD
		}}
	_, text, _ := RenderWeeklyDigest(CollectWeeklyFacts(context.Background(), src, time.Date(2026, 11, 23, 8, 0, 0, 0, time.UTC)))
	for _, want := range []string{"Config drift: 1 of 2 checked stacks differ: shop", "16.00 USD for 1 apps, 1 without limits not priced"} {
		if !strings.Contains(text, want) {
			t.Errorf("text missing %q:\n%s", want, text)
		}
	}
}
