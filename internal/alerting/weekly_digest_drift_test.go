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

type fakeFleet struct{ now time.Time }

func (fakeFleet) ListNodes(context.Context) ([]store.Node, error) {
	return []store.Node{{ID: "n1", Name: "edge"}, {ID: "n2", Name: "worker", Status: store.NodeStatusOffline}}, nil
}

func (f fakeFleet) ListNodeMoves(context.Context, store.NodeMoveFilter) ([]store.NodeMove, error) {
	at := f.now.Add(-time.Hour).Format(time.RFC3339)
	old := f.now.Add(-30 * 24 * time.Hour).Format(time.RFC3339)
	return []store.NodeMove{
		{Status: store.NodeMoveStatusSucceeded, StartedAt: at},
		{Status: store.NodeMoveStatusRolledBack, StartedAt: at},
		{Status: store.NodeMoveStatusSucceeded, StartedAt: old},
	}, nil
}

func (f fakeFleet) ListBackupDrills(context.Context, string, string, string, int) ([]store.BackupDrill, error) {
	at := f.now.Add(-time.Hour).Format(time.RFC3339)
	return []store.BackupDrill{
		{Status: store.DrillStatusPassed, DatabaseName: "orders", StartedAt: at},
		{Status: store.DrillStatusFailed, ServiceName: "web", VolumeName: "data", StartedAt: at},
	}, nil
}

func TestWeeklyDigestServersMovesAndRestoreProof(t *testing.T) {
	now := time.Date(2026, 11, 23, 8, 0, 0, 0, time.UTC)
	fleet := fakeFleet{now: now}
	_, text, _ := RenderWeeklyDigest(CollectWeeklyFacts(context.Background(), WeeklySources{Nodes: fleet, Moves: fleet, Drills: fleet}, now))
	for _, want := range []string{
		"Servers: 2, 1 offline: worker",
		"Moves between servers: 1 succeeded, 1 failed, 0 still running",
		"Restore proof: 1 drills passed, 1 failed: web/data",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text missing %q:\n%s", want, text)
		}
	}
}
