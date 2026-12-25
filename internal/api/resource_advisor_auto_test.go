package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/resourceadvisor"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

func TestResourceAdvisorAutoApply(t *testing.T) {
	experimental.Set(experimental.All()...)
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	env := map[string]string{"APP_ADVISOR_AUTO_APPLY": "true"}
	rt.runtimeSettings = runtimesettings.New(db, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	fake := &fakeExecAppRuntime{inspectState: &docker.ContainerState{ID: "c1", Running: true}}
	rt.execRuntime = func(string) (docker.Runtime, error) { return fake, nil }
	tel := &advisorAutoTel{}
	rt.telemetry = tel
	ctx := context.Background()
	svc := store.DesiredService{Name: "web", Image: "img:1", Port: 3000, Resources: &store.ServiceResources{MemoryBytes: 1000 * testMiB}}
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	health := func(status reconcile.ConditionStatus) {
		t.Helper()
		if err := db.UpsertConditions(ctx, applicationControllerName("web"), []reconcile.Condition{{Type: "Ready", Status: status, LastTransitionTime: time.Now()}}); err != nil {
			t.Fatal(err)
		}
	}
	seed := func() {
		rt.advisor.mu.Lock()
		defer rt.advisor.mu.Unlock()
		rt.advisor.at = time.Now()
		rt.advisor.findings = []resourceadvisor.Finding{{
			ID: "memory_over_provisioned:app:web", Resource: resourceadvisor.Ref{Kind: resourceadvisor.ResourceApp, Name: "web"},
			Action:   &resourceadvisor.Action{Type: resourceadvisor.ActionSetMemoryLimit, Current: 1000 * testMiB, Value: 200 * testMiB},
			Evidence: resourceadvisor.Evidence{WindowSeconds: 168 * 3600, Samples: 2000, Max: float64(100 * testMiB), Series: make([]resourceadvisor.Point, 168)},
		}}
	}
	tick := func(at time.Time) store.AdvisorAutoApply {
		t.Helper()
		seed()
		if err := rt.advisorAutoTick(ctx, at); err != nil {
			t.Fatal(err)
		}
		a, err := db.GetAdvisorAutoApply(ctx, "web")
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	memory := func() int64 {
		got, err := db.GetDesiredService(ctx, "web")
		if err != nil {
			t.Fatal(err)
		}
		return got.Resources.MemoryBytes
	}
	now := time.Now().Add(-101 * time.Hour)

	health(reconcile.ConditionTrue)
	path := "/api/v1/resource-advisor/apps/web/auto-apply"
	put := func(body string) {
		t.Helper()
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, path, body))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"enabled":true`) {
			t.Fatalf("put = %d %s", rec.Code, rec.Body.String())
		}
	}
	put(`{"opt_out":true}`)
	if tick(now); memory() != 1000*testMiB {
		t.Fatal("opted out app was changed")
	}
	put(`{"opt_out":false}`)
	if err := db.UpdateServiceReplicaNodes(ctx, "web", []string{"n1", "n2"}); err != nil {
		t.Fatal(err)
	}
	if tick(now); memory() != 1000*testMiB {
		t.Fatal("app with replicas on two servers was changed from one server's history")
	}
	seed()
	if rec := advisorPost(t, rt, cookie, "memory_over_provisioned:app:web", "apply", `{"confirm":true}`); rec.Code != http.StatusConflict || memory() != 1000*testMiB {
		t.Fatalf("manual apply on a spread app = %d %s, memory %d", rec.Code, rec.Body.String(), memory())
	}
	if err := db.UpdateServiceReplicaNodes(ctx, "web", nil); err != nil {
		t.Fatal(err)
	}

	a := tick(now)
	if a.Status != store.AdvisorAutoVerifying || memory() != 750*testMiB {
		t.Fatalf("apply = %+v, memory %d", a, memory())
	}
	time.Sleep(2 * time.Millisecond)
	health(reconcile.ConditionFalse)
	a = tick(now.Add(time.Minute))
	if a.Status != store.AdvisorAutoReverted || memory() != 1000*testMiB || a.Failures != 1 || !a.BackoffUntil.After(now.Add(47*time.Hour)) {
		t.Fatalf("revert = %+v, memory %d", a, memory())
	}
	health(reconcile.ConditionTrue)
	if tick(now.Add(25 * time.Hour)); memory() != 1000*testMiB {
		t.Fatal("changed during backoff")
	}
	if a = tick(now.Add(49 * time.Hour)); a.Status != store.AdvisorAutoVerifying {
		t.Fatalf("after backoff = %+v", a)
	}
	if a = tick(now.Add(50 * time.Hour)); a.Status != store.AdvisorAutoApplied || a.Failures != 0 || memory() != 750*testMiB {
		t.Fatalf("kept = %+v, memory %d", a, memory())
	}
	audit, err := db.ListAuditEntries(ctx, 100, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	changes := 0
	for _, e := range audit {
		if e.Action == advisorAutoAuditAction {
			changes++
		}
	}
	events, err := db.ListAppEvents(ctx, "web", nil, time.Time{}, nil, 50)
	if err != nil || changes != 3 || len(events) < 3 {
		t.Fatalf("audit %d, events %d, %v", changes, len(events), err)
	}

	locked := store.DeployFreezeWindow{Scope: store.DeployFreezeScopeApp("web"), Cron: "* * * * *", Duration: time.Hour, Timezone: "UTC", Reason: "frozen"}
	if _, err := db.ReplaceDeployFreezeWindows(ctx, locked.Scope, []store.DeployFreezeWindow{locked}); err != nil {
		t.Fatal(err)
	}
	if got := tick(now.Add(100 * time.Hour)); got.Status != store.AdvisorAutoApplied || memory() != 750*testMiB {
		t.Fatalf("changed during a freeze: %+v", got)
	}

	// A change that never reaches the container is restored and counted.
	if _, err := db.ReplaceDeployFreezeWindows(ctx, locked.Scope, nil); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	fake.updateResourcesErr = errors.New("refused")
	if a = tick(now.Add(200 * time.Hour)); a.Status != store.AdvisorAutoFailed || a.Failures != 1 || a.BackoffUntil.IsZero() || memory() != 1000*testMiB {
		t.Fatalf("not live = %+v, memory %d", a, memory())
	}
	fake.updateResourcesErr = nil

	// Without usage data the change is never reported as applied.
	tel.missing = true
	tick(now.Add(400 * time.Hour))
	if a = tick(now.Add(400*time.Hour + 11*time.Minute)); a.Status != store.AdvisorAutoVerifying {
		t.Fatalf("missing telemetry = %+v", a)
	}
	if a = tick(now.Add(401 * time.Hour)); a.Status != store.AdvisorAutoInconclusive {
		t.Fatalf("missing telemetry end = %+v", a)
	}
	tel.missing = false

	// Neither is it on health recorded before the change.
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(1000 * time.Hour)
	tick(later)
	if a = tick(later.Add(time.Hour)); a.Status != store.AdvisorAutoInconclusive {
		t.Fatalf("stale health = %+v", a)
	}

	// A deploy after the change supersedes it, without a revert.
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	later = later.Add(1000 * time.Hour)
	tick(later)
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "d1", ServiceName: "web", Image: "img:2", Source: store.DeployAttemptSourceImage, Status: store.DeployAttemptStatusSucceeded, StartedAt: later.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if a = tick(later.Add(time.Hour)); a.Status != store.AdvisorAutoSuperseded || memory() != 750*testMiB {
		t.Fatalf("deploy = %+v, memory %d", a, memory())
	}

	// Under an emergency lock the revert waits.
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	later = later.Add(1000 * time.Hour)
	tick(later)
	tel.oom = true
	if err := db.SetEmergencyLock(ctx, "test", "incident", time.Now()); err != nil {
		t.Fatal(err)
	}
	if a = tick(later.Add(time.Minute)); a.Status != store.AdvisorAutoVerifying || memory() != 750*testMiB {
		t.Fatalf("locked revert = %+v, memory %d", a, memory())
	}
}

type advisorAutoTel struct {
	TelemetryQuerier
	missing, oom bool
}

func (f *advisorAutoTel) QueryMetrics(_ context.Context, _, _ string, from, _ time.Time) ([]telemetry.Sample, error) {
	if f.missing {
		return nil, nil
	}
	return []telemetry.Sample{{Timestamp: from, Value: 1}}, nil
}

func (f *advisorAutoTel) QueryLogs(context.Context, string, time.Time, time.Time, string) ([]telemetry.LogEntry, error) {
	if f.oom {
		return []telemetry.LogEntry{{Message: "out of memory"}}, nil
	}
	return nil, nil
}

// failingAdvisorDeploys makes every verify pass fail.
type failingAdvisorDeploys struct{ DeployAttemptStore }

func (failingAdvisorDeploys) ListDeployAttempts(context.Context, string) ([]store.DeployAttempt, error) {
	return nil, errors.New("unreadable")
}

func TestResourceAdvisorAutoVerifyGivesUp(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
	rt.deployAttempts = failingAdvisorDeploys{rt.deployAttempts}
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 3000, Resources: &store.ServiceResources{MemoryBytes: 750 * testMiB}}); err != nil {
		t.Fatal(err)
	}
	row := store.AdvisorAutoApply{AppName: "web", Status: store.AdvisorAutoVerifying, Dimension: advisorDimensionMemory, Before: 1000 * testMiB, After: 750 * testMiB, AppliedAt: time.Now()}
	if err := db.SaveAdvisorAutoApply(ctx, row); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		if err := rt.advisorAutoTick(ctx, time.Now()); err == nil {
			t.Fatal("want an error")
		}
	}
	got, err := db.GetAdvisorAutoApply(ctx, "web")
	if err != nil || got.Status != store.AdvisorAutoFailed {
		t.Fatalf("state = %+v, %v", got, err)
	}
	events, err := db.ListAppEvents(ctx, "web", nil, time.Time{}, nil, 10)
	if err != nil || len(events) != 1 {
		t.Fatalf("events = %d, %v", len(events), err)
	}
}

func TestSaveAdvisorLimitsKeepsConcurrentEdit(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 3000, Resources: &store.ServiceResources{MemoryBytes: 1000, NanoCPUs: 10}}); err != nil {
		t.Fatal(err)
	}
	edit := func(memory, cpu int64) store.DesiredService {
		stale, err := db.GetDesiredService(ctx, "web")
		if err != nil {
			t.Fatal(err)
		}
		fresh := *stale
		fresh.Resources = &store.ServiceResources{MemoryBytes: memory, NanoCPUs: cpu}
		if err := db.SaveDesiredService(ctx, fresh); err != nil {
			t.Fatal(err)
		}
		return *stale
	}
	if _, _, err := rt.saveAdvisorLimits(ctx, edit(1000, 20), advisorDimensionMemory, 1000, 750); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetDesiredService(ctx, "web")
	if err != nil || got.Resources.MemoryBytes != 750 || got.Resources.NanoCPUs != 20 {
		t.Fatalf("resources = %+v, %v", got.Resources, err)
	}
	if _, _, err := rt.saveAdvisorLimits(ctx, edit(900, 20), advisorDimensionMemory, 750, 500); !errors.Is(err, errAdvisorStale) {
		t.Fatalf("err = %v", err)
	}
	if got, err = db.GetDesiredService(ctx, "web"); err != nil || got.Resources.MemoryBytes != 900 {
		t.Fatalf("resources = %+v, %v", got.Resources, err)
	}
}
