package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/quota"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

func fleetMemoryCall[T any](t *testing.T, rt *Router, cookie *http.Cookie, method, path, body string) T {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("%s %s = %d %s", method, path, rec.Code, rec.Body.String())
	}
	return out
}

// seedMemoryHistory writes one reading per hour, newest first, ending now.
func seedMemoryHistory(t *testing.T, tdb *telemetry.DB, app string, hours int, mib float64) {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Second)
	var samples []telemetry.Sample
	for i := range hours {
		samples = append(samples, telemetry.Sample{
			ResourceID: resourceIDForApp(app), Metric: "memory_usage_bytes",
			Timestamp: now.Add(-time.Duration(i) * time.Hour), Value: mib * testMiB,
		})
	}
	if err := tdb.WriteSamples(context.Background(), samples); err != nil {
		t.Fatal(err)
	}
}

// useMemoryRuntime makes every replica run and use mib of memory.
func useMemoryRuntime(rt *Router, mib uint64) *appContainersRuntime {
	fake := &appContainersRuntime{
		fakeExecAppRuntime: &fakeExecAppRuntime{inspectState: &docker.ContainerState{ID: "c1", Running: true}},
		stats:              docker.ContainerStats{MemoryUsageBytes: mib * testMiB},
	}
	rt.execRuntime = func(string) (docker.Runtime, error) { return fake, nil }
	return fake
}

// halfLiveRuntime takes a live update on the first call only.
type halfLiveRuntime struct {
	*appContainersRuntime
	calls int
}

func (f *halfLiveRuntime) UpdateResources(context.Context, string, docker.Resources) error {
	f.calls++
	if f.calls > 1 {
		return errors.New("busy")
	}
	return nil
}

func setMemoryLimit(t *testing.T, rt *Router, cookie *http.Cookie, name string, mib int64) memoryLimitResult {
	t.Helper()
	body := fmt.Sprintf(`{"limits":[{"name":%q,"memory_bytes":%d}]}`, name, mib*testMiB)
	return memoryLimitRows(fleetMemoryCall[memoryLimitsResponse](t, rt, cookie, http.MethodPost, "/api/v1/fleet-audit/memory-limits", body))[name]
}

func memoryPlanRows(plan memoryPlanResource) map[string]memoryPlanApp {
	out := map[string]memoryPlanApp{}
	for _, a := range plan.Apps {
		out[a.Name] = a
	}
	return out
}

func memoryLimitRows(res memoryLimitsResponse) map[string]memoryLimitResult {
	out := map[string]memoryLimitResult{}
	for _, r := range res.Results {
		out[r.Name] = r
	}
	return out
}

func TestFleetMemoryPlanSuggestsOnlyWithHistory(t *testing.T) {
	rt, db, tdb := newTestRouterWithTelemetry(t)
	cookie := loginTestSession(t, rt, db)
	rt.hostMemory = func() (int64, int64, error) { return 600 * testMiB, 0, nil }
	useMemoryRuntime(rt, 150)
	for _, name := range []string{"busy", "fresh", "empty", "limited"} {
		seedApp(t, db, name)
	}
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{
		Name: "limited", Image: "img:v1", Port: 3000, Replicas: 2, Resources: &store.ServiceResources{MemoryBytes: 200 * testMiB},
	}); err != nil {
		t.Fatal(err)
	}
	seedMemoryHistory(t, tdb, "busy", 40, 200)
	seedMemoryHistory(t, tdb, "fresh", 2, 200)

	plan := fleetMemoryCall[memoryPlanResource](t, rt, cookie, http.MethodGet, "/api/v1/fleet-audit/memory-plan", "")
	rows := memoryPlanRows(plan)
	if len(rows) != 3 {
		t.Fatalf("apps = %+v, want the three without a limit", plan.Apps)
	}
	if got := rows["busy"]; !got.Editable || got.SuggestedBytes <= got.PeakBytes || got.P99Bytes != 200*testMiB {
		t.Errorf("busy = %+v, want a value above its peak", got)
	}
	for _, name := range []string{"fresh", "empty"} {
		if got := rows[name]; got.SuggestedBytes != 0 || got.Code != memoryNoHistory || !got.Editable {
			t.Errorf("%s = %+v, want no value and the reason", name, got)
		}
	}
	if len(plan.Servers) != 1 || plan.Servers[0].LimitBytes != 400*testMiB || !plan.Servers[0].OverCommitted {
		t.Errorf("servers = %+v, want one over-committed server with 400 MiB of limits", plan.Servers)
	}
	if svc, err := db.GetDesiredService(context.Background(), "busy"); err != nil || !lacksMemoryLimit(*svc) {
		t.Errorf("the plan changed the app: %+v %v", svc, err)
	}
}

func TestFleetMemoryPlanTelemetryOff(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	useMemoryRuntime(rt, 100)
	plan := fleetMemoryCall[memoryPlanResource](t, rt, cookie, http.MethodGet, "/api/v1/fleet-audit/memory-plan", "")
	if !plan.TelemetryOff || len(plan.Apps) != 1 || plan.Apps[0].Code != memoryNoTelemetry || plan.Apps[0].SuggestedBytes != 0 {
		t.Fatalf("plan = %+v, want no value and the telemetry reason", plan)
	}
}

func TestFleetMemoryScopedCallerSeesOwnAppsOnly(t *testing.T) {
	f := newVisibilityFixture(t)
	rec := f.do(t, asGuestSession, http.MethodGet, "/api/v1/fleet-audit/memory-plan", "")
	var plan memoryPlanResource
	if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("plan = %d %s", rec.Code, rec.Body.String())
	}
	if _, leaked := memoryPlanRows(plan)["prod-web"]; leaked || plan.Servers != nil {
		t.Errorf("scoped plan = %+v, want no production app and no server totals", plan)
	}
	f.do(t, asGuestSession, http.MethodPost, "/api/v1/fleet-audit/memory-limits", `{"limits":[{"name":"prod-web","memory_bytes":1073741824}]}`)
	if svc, err := f.db.GetDesiredService(context.Background(), "prod-web"); err != nil || !lacksMemoryLimit(*svc) {
		t.Errorf("a scoped caller changed prod-web: %+v %v", svc, err)
	}
}

func TestFleetMemoryLimitsAnswerPerApp(t *testing.T) {
	ctx := context.Background()
	rt, db, tdb := newTestRouterWithTelemetry(t)
	cookie := loginTestSession(t, rt, db)
	fake := useMemoryRuntime(rt, 300)
	for _, name := range []string{"ok", "under-use", "under-p99", "taken", "locked"} {
		seedApp(t, db, name)
	}
	seedMemoryHistory(t, tdb, "under-p99", 40, 400)
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "taken", Image: "img:v1", Port: 3000, Resources: &store.ServiceResources{MemoryBytes: 256 * testMiB}}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAppProtection(ctx, "locked", "demo week", "test"); err != nil {
		t.Fatal(err)
	}

	// 350 MiB is above the live reading of 300 MiB but under the p99 of "under-p99".
	res := fleetMemoryCall[memoryLimitsResponse](t, rt, cookie, http.MethodPost, "/api/v1/fleet-audit/memory-limits", `{"limits":[
		{"name":"under-use","memory_bytes":268435456},{"name":"under-p99","memory_bytes":367001600},
		{"name":"taken","memory_bytes":1073741824},{"name":"locked","memory_bytes":1073741824},
		{"name":"ghost","memory_bytes":1073741824},{"name":"ok","memory_bytes":536870912}]}`)
	rows := memoryLimitRows(res)
	for name, want := range map[string]struct{ status, text string }{
		"under-use": {memoryLimitRefused, "current use"},
		"under-p99": {memoryLimitRefused, "p99"},
		"taken":     {memoryLimitSkipped, "already has a limit"},
		"locked":    {memoryLimitRefused, "demo week"},
		"ghost":     {memoryLimitNotFound, "not found"},
		"ok":        {memoryLimitApplied, "not restarted"},
	} {
		if got := rows[name]; got.Status != want.status || !strings.Contains(got.Message, want.text) {
			t.Errorf("%s = %+v, want %s naming %q", name, got, want.status, want.text)
		}
	}
	if !rows["ok"].AppliedLive || fake.updateResourcesCalls != 1 || fake.updateResourcesResources.MemoryBytes != 512*testMiB {
		t.Errorf("live update = %+v, calls %d", fake.updateResourcesResources, fake.updateResourcesCalls)
	}
	for name, want := range map[string]int64{"ok": 512 * testMiB, "taken": 256 * testMiB} {
		if svc, err := db.GetDesiredService(ctx, name); err != nil || lacksMemoryLimit(*svc) || svc.Resources.MemoryBytes != want {
			t.Errorf("%s stored = %+v %v, want %d", name, svc, err, want)
		}
	}
	for _, name := range []string{"under-use", "under-p99", "locked"} {
		if svc, err := db.GetDesiredService(ctx, name); err != nil || !lacksMemoryLimit(*svc) {
			t.Errorf("%s was changed: %+v %v", name, svc, err)
		}
	}
}

func TestFleetMemoryLimitsKeepQuotaAndUnreadableUse(t *testing.T) {
	ctx := context.Background()
	rt, db, cookie, proj := quotaFixture(t)
	if code, body := createQuotaApp(t, rt, cookie, "a1", proj, ""); code != http.StatusCreated {
		t.Fatalf("create = %d %s", code, body)
	}
	useMemoryRuntime(rt, 10)
	if err := db.SetQuota(ctx, quota.ScopeProject, proj, quota.Amounts{MemoryBytes: 100 * testMiB}); err != nil {
		t.Fatal(err)
	}
	if got := setMemoryLimit(t, rt, cookie, "a1", 512); got.Status != memoryLimitRefused || !strings.Contains(got.Message, "quota") {
		t.Errorf("over quota = %+v, want refused naming the quota", got)
	}
	rt.execRuntime = nil
	if got := setMemoryLimit(t, rt, cookie, "a1", 64); got.Status != memoryLimitRefused || !strings.Contains(got.Message, "could not be read") {
		t.Errorf("unreadable use = %+v, want refused", got)
	}
}

func TestFleetMemoryHoldsAppsWhoseUseIsNotMeasured(t *testing.T) {
	ctx := context.Background()
	rt, db, tdb := newTestRouterWithTelemetry(t)
	cookie := loginTestSession(t, rt, db)
	useMemoryRuntime(rt, 50)
	for _, name := range []string{"spread", "workers", "sized"} {
		seedApp(t, db, name)
		seedMemoryHistory(t, tdb, name, 40, 60)
	}
	if err := db.UpdateServiceReplicaNodes(ctx, "spread", []string{"n1", "n2"}); err != nil {
		t.Fatal(err)
	}
	worker := spec.Process{Command: []string{"work"}}
	if err := db.SaveServiceProcesses(ctx, "workers", "img:v1", map[string]spec.Process{"queue": worker}); err != nil {
		t.Fatal(err)
	}
	worker.Resources = &spec.Resources{Memory: "128Mi"}
	if err := db.SaveServiceProcesses(ctx, "sized", "img:v1", map[string]spec.Process{"queue": worker}); err != nil {
		t.Fatal(err)
	}
	rows := memoryPlanRows(fleetMemoryCall[memoryPlanResource](t, rt, cookie, http.MethodGet, "/api/v1/fleet-audit/memory-plan", ""))
	for name, code := range map[string]string{"spread": memoryHoldSpread, "workers": memoryHoldWorkers} {
		if got := rows[name]; got.Editable || got.Code != code || got.SuggestedBytes != 0 {
			t.Errorf("%s = %+v, want held with %s", name, got, code)
		}
		if got := setMemoryLimit(t, rt, cookie, name, 512); got.Status != memoryLimitRefused {
			t.Errorf("%s write = %+v, want refused", name, got)
		}
	}
	if got := rows["sized"]; !got.Editable || got.SuggestedBytes == 0 {
		t.Errorf("sized = %+v, want a value: its worker has its own limit", got)
	}
}

func TestFleetMemoryLimitKeepsHeadroomAndMinimum(t *testing.T) {
	ctx := context.Background()
	rt, db, tdb := newTestRouterWithTelemetry(t)
	cookie := loginTestSession(t, rt, db)
	useMemoryRuntime(rt, 10)
	for _, name := range []string{"tiny", "stopped", "grown"} {
		seedApp(t, db, name)
	}
	for mib, text := range map[int64]string{0: "not accepted by Docker", 5: "not accepted by Docker", 11: "too close to current use"} {
		if got := setMemoryLimit(t, rt, cookie, "tiny", mib); got.Status != memoryLimitRefused || !strings.Contains(got.Message, text) {
			t.Errorf("%d MiB = %+v, want refused with %q", mib, got, text)
		}
	}
	if err := db.UpdateServiceSuspended(ctx, "stopped", true); err != nil {
		t.Fatal(err)
	}
	rt.execRuntime = func(string) (docker.Runtime, error) {
		return &appContainersRuntime{fakeExecAppRuntime: &fakeExecAppRuntime{}}, nil
	}
	if got := setMemoryLimit(t, rt, cookie, "stopped", 512); got.Status != memoryLimitRefused || !strings.Contains(got.Message, "stopped") {
		t.Errorf("stopped = %+v, want refused without history", got)
	}
	// The stored history is lower than what the app really uses now.
	useMemoryRuntime(rt, 500)
	seedMemoryHistory(t, tdb, "grown", 40, 60)
	rows := memoryPlanRows(fleetMemoryCall[memoryPlanResource](t, rt, cookie, http.MethodGet, "/api/v1/fleet-audit/memory-plan", ""))
	if got := rows["grown"]; got.SuggestedBytes != 0 || got.Code != memoryLiveAbove || got.MinimumBytes < 650*testMiB {
		t.Errorf("grown = %+v, want no value under its live use", got)
	}
}

func TestFleetMemoryLimitReportsPartialLiveUpdate(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "web", Image: "img:v1", Port: 3000, Replicas: 3}); err != nil {
		t.Fatal(err)
	}
	fake := &halfLiveRuntime{appContainersRuntime: useMemoryRuntime(rt, 50)}
	rt.execRuntime = func(string) (docker.Runtime, error) { return fake, nil }
	got := setMemoryLimit(t, rt, cookie, "web", 512)
	if got.Status != memoryLimitApplied || got.AppliedLive || got.AppliedReplicas != 1 || got.Replicas != 3 || !strings.Contains(got.Message, "applied to 1 of 3") {
		t.Errorf("result = %+v, want 1 of 3", got)
	}
}
