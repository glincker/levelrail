package incident

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/monitor"
	"github.com/glincker/levelrail/internal/store"
)

func TestOpener_SweepResolvesSkippedMonitor(t *testing.T) {
	ctx := context.Background()
	o, db, _ := setup(t, testCfg(), &fakeGuard{})
	o.Handle(ctx, tr("m1", monitor.StateDown))
	o.SetMonitors(&fakeMonitors{list: []monitor.Monitor{{ID: "m1", Enabled: true}},
		status: map[string]monitor.Status{"m1": {State: monitor.StateAppStopped}}})
	o.Sweep(ctx)
	for _, i := range open(t, db) {
		if i.InternalState != store.IncidentStateResolved {
			t.Fatalf("incident %s still %s for a stopped app", i.SourceRef, i.InternalState)
		}
	}
}
