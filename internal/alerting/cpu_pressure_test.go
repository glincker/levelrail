package alerting

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

type cpuSeries map[string][]telemetry.Sample

func (c cpuSeries) QueryMetrics(_ context.Context, resource, metric string, from, to time.Time) ([]telemetry.Sample, error) {
	var out []telemetry.Sample
	for _, s := range c[resource+"/"+metric] {
		if !s.Timestamp.Before(from) && !s.Timestamp.After(to) {
			out = append(out, s)
		}
	}
	return out, nil
}

func (c cpuSeries) fill(key string, from, to time.Time, v float64) {
	for at := from; !at.After(to); at = at.Add(30 * time.Second) {
		c[key] = append(c[key], telemetry.Sample{Timestamp: at, Value: v})
	}
}

func TestCPUPressureSustainedHysteresisCooldown(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	m := cpuSeries{}
	key := "node:n1/" + telemetry.MetricHostCPUStealPercent
	subjects := []CPUSubject{{Key: "n1", Label: "edge", ResourceID: "node:n1", Metric: telemetry.MetricHostCPUStealPercent}}
	p := CPUAlertPolicy{StealPercent: 10, StealWindow: 10 * time.Minute, HysteresisPercent: 20, Cooldown: 30 * time.Minute}
	r := Rule{ID: "r", Kind: KindCPUPressure, Metric: CPUSignalHostSteal}
	var st map[string]CPUSubjectState
	var notices []string
	step := func(at time.Time) {
		t.Helper()
		var err error
		r, notices, st, err = EvaluateCPUPressure(context.Background(), subjects, m, r, p, st, at)
		if err != nil {
			t.Fatal(err)
		}
	}

	m.fill(key, t0.Add(-2*time.Minute), t0, 40)
	step(t0)
	if r.Firing {
		t.Fatal("a short spike must not fire")
	}
	m.fill(key, t0.Add(30*time.Second), t0.Add(10*time.Minute), 40)
	step(t0.Add(10 * time.Minute))
	if !r.Firing || len(notices) != 1 || !strings.Contains(notices[0], "throttling") || !strings.Contains(notices[0], "oversold") {
		t.Fatalf("firing=%v notices=%v", r.Firing, notices)
	}
	m.fill(key, t0.Add(630*time.Second), t0.Add(22*time.Minute), 9)
	step(t0.Add(22 * time.Minute))
	if !r.Firing {
		t.Fatal("just under the threshold is inside the hysteresis band and must stay firing")
	}
	step(t0.Add(40 * time.Minute))
	if !r.Firing {
		t.Fatal("missing data is unknown and must not recover")
	}
	m.fill(key, t0.Add(41*time.Minute), t0.Add(52*time.Minute), 1)
	step(t0.Add(52 * time.Minute))
	if r.Firing {
		t.Fatal("a sustained low reading must recover")
	}
	m.fill(key, t0.Add(53*time.Minute), t0.Add(65*time.Minute), 40)
	step(t0.Add(65 * time.Minute))
	if r.Firing {
		t.Fatal("cooldown must block an immediate refire")
	}
	m.fill(key, t0.Add(66*time.Minute), t0.Add(83*time.Minute), 40)
	step(t0.Add(83 * time.Minute))
	if !r.Firing {
		t.Fatal("must refire after cooldown")
	}
}

func TestCPUPressureRuleOverridesAndRestart(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	m := cpuSeries{}
	m.fill("service:web/cpu_percent", now.Add(-5*time.Minute), now, 50)
	subjects := []CPUSubject{{Key: "web", Label: "app web", ResourceID: "service:web", Metric: "cpu_percent"}}
	p := CPUAlertPolicy{ContainerPercent: 90, ContainerWindow: 15 * time.Minute, HysteresisPercent: 20}
	r := Rule{ID: "r", Kind: KindCPUPressure, Metric: CPUSignalContainer, Threshold: 40, ForDuration: 5 * time.Minute}
	got, _, _, err := EvaluateCPUPressure(context.Background(), subjects, m, r, p, nil, now)
	if err != nil || !got.Firing {
		t.Fatalf("rule threshold and window must override settings: firing=%v err=%v", got.Firing, err)
	}
	r = Rule{ID: "r", Kind: KindCPUPressure, Metric: CPUSignalContainer, Threshold: 55, ForDuration: 5 * time.Minute, Firing: true}
	got, _, _, err = EvaluateCPUPressure(context.Background(), subjects, m, r, p, nil, now)
	if err != nil || !got.Firing {
		t.Fatalf("a firing rule after restart stays firing inside the band: firing=%v err=%v", got.Firing, err)
	}
}

func TestSeedDefaultsRespectsExistingCPURules(t *testing.T) {
	db := newTestDeployNotifyDB(t)
	ctx := context.Background()
	if err := db.SaveRule(ctx, Rule{ID: "mine", Name: "cpu", Kind: KindNodeCPU, ResourceID: DefaultRuleResource, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := db.SeedDefaults(ctx, DefaultsConfig{}); err != nil {
		t.Fatal(err)
	}
	host, err := db.GetRule(ctx, "default-cpu-host")
	if err != nil || host.Enabled {
		t.Fatalf("host CPU default must be seeded off beside the operator's rule: %+v %v", host, err)
	}
	steal, err := db.GetRule(ctx, "default-cpu-steal")
	if err != nil || !steal.Enabled || steal.Metric != CPUSignalHostSteal {
		t.Fatalf("steal default must be on: %+v %v", steal, err)
	}
}

var _ NodeSource = (*store.DB)(nil)
