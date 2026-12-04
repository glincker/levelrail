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

func TestCPUCooldownSurvivesRestart(t *testing.T) {
	ctx := context.Background()
	db := newTestDeployNotifyDB(t)
	r := Rule{ID: "r", Name: "r", Kind: KindCPUPressure, Metric: CPUSignalHostSteal, ResourceID: DefaultRuleResource, Enabled: true}
	if err := db.SaveRule(ctx, r); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	key := telemetry.LocalNodeResourceID("") + "/" + telemetry.MetricHostCPUStealPercent
	m := cpuSeries{}
	m.fill(key, now.Add(-10*time.Minute), now, 40)
	m.fill(key, now.Add(30*time.Second), now.Add(11*time.Minute), 1)
	m.fill(key, now.Add(12*time.Minute), now.Add(23*time.Minute), 40)
	engine := func() *Engine {
		e := &Engine{rules: db, metrics: m}
		e.SetCPUAlerts(func() CPUAlertPolicy {
			return CPUAlertPolicy{StealPercent: 10, StealWindow: 10 * time.Minute, Cooldown: time.Hour}
		})
		e.SetLocalCPUNode("")
		return e
	}
	first := engine()
	fired, _, err := first.evaluateCPURule(ctx, r, now)
	if err != nil || !fired.Firing {
		t.Fatalf("must fire first: %+v %v", fired, err)
	}
	cleared, _, err := first.evaluateCPURule(ctx, fired, now.Add(11*time.Minute))
	if err != nil || cleared.Firing {
		t.Fatalf("must clear: %+v %v", cleared, err)
	}
	again, _, err := engine().evaluateCPURule(ctx, cleared, now.Add(23*time.Minute))
	if err != nil || again.Firing {
		t.Fatalf("cooldown must survive a restart: %+v %v", again, err)
	}
}
