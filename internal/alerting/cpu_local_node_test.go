package alerting

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

func TestHostCPUAlertFiresOnSingleNodeWithMeshOff(t *testing.T) {
	ctx := context.Background()
	db := newTestDeployNotifyDB(t)
	tdb, err := telemetry.Open(ctx, filepath.Join(t.TempDir(), "telemetry.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tdb.Close() })
	now := time.Now()
	busy, steal := 99.0, 50.0
	var samples []telemetry.Sample
	for at := now.Add(-time.Hour); !at.After(now); at = at.Add(30 * time.Second) {
		samples = append(samples, telemetry.HostCPUSamples(telemetry.LocalNodeResourceID(""), at, telemetry.HostCPU{BusyPercent: &busy, StealPercent: &steal}, 2)...)
	}
	if err := tdb.WriteSamples(ctx, samples); err != nil {
		t.Fatal(err)
	}
	for id, signal := range map[string]string{"busy": CPUSignalHostBusy, "steal": CPUSignalHostSteal} {
		if err := db.SaveRule(ctx, Rule{ID: id, Name: id, Kind: KindCPUPressure, Metric: signal, ResourceID: DefaultRuleResource, Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	e := NewEngine(db, telemetry.NewLocalFederator(tdb), nil, nil, nil, nil, 0, 0, &fakeNodeSource{}, 0, 0, nil, 0, 0, nil, nil, 0, nil, 0, func(Rule) Notifier { return &spyNotifier{} }, nil)
	e.SetCPUAlerts(func() CPUAlertPolicy {
		return CPUAlertPolicy{HostPercent: 90, HostWindow: 15 * time.Minute, StealPercent: 10, StealWindow: 15 * time.Minute}
	})
	e.SetLocalCPUNode("")
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"busy", "steal"} {
		r, err := db.GetRule(ctx, id)
		if err != nil || !r.Firing {
			t.Fatalf("%s must fire with mesh off: %+v %v", id, r, err)
		}
	}
}

func TestLocalCPUSubjectIsNotDuplicatedWithMeshOn(t *testing.T) {
	e := &Engine{nodes: &fakeNodeSource{nodes: []store.Node{{ID: "n1", Name: "hub"}}}}
	e.SetLocalCPUNode("n1")
	got, err := e.cpuSubjects(context.Background(), Rule{Kind: KindCPUPressure, Metric: CPUSignalHostBusy})
	if err != nil || len(got) != 1 || got[0].ResourceID != telemetry.LocalNodeResourceID("n1") {
		t.Fatalf("subjects = %+v %v", got, err)
	}
}
