package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/changeguard"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

type changeGuardContainers struct{ list []docker.ContainerState }

func (c *changeGuardContainers) ListByPrefix(context.Context, string) ([]docker.ContainerState, error) {
	return c.list, nil
}

func TestAppChangeGuard(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	tdb, err := telemetry.Open(ctx, filepath.Join(t.TempDir(), "telemetry.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tdb.Close() })
	WithTelemetryQuerier(telemetry.NewLocalFederator(tdb))(f.rt)
	containers := &changeGuardContainers{}
	WithContainerLister(containers)(f.rt)

	if err := tdb.WriteSamples(ctx, []telemetry.Sample{
		{ResourceID: resourceIDForApp(appA), Metric: "cpu_percent", Timestamp: time.Now().Add(-30 * time.Second), Value: 1},
	}); err != nil {
		t.Fatal(err)
	}
	saveEnv(t, f, appA, func(s *store.DesiredService) { s.Env = map[string]string{"MODE": "prod"} })
	saveEnv(t, f, appA, func(s *store.DesiredService) { s.Env = map[string]string{"MODE": "broken"} })

	mux := http.NewServeMux()
	f.rt.registerChangeGuardRoutes(mux)
	get := func() (appChangeGuardResource, string) {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/apps/"+appA+"/change-guard", nil)
		withCookie(f.cookies[store.TeamRoleOwner])(req)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var out appChangeGuardResource
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("change guard = %d %s", rec.Code, rec.Body.String())
		}
		return out, rec.Body.String()
	}

	got, body := get()
	if got.Verdict != changeguard.VerdictCannotTell || got.AppliedAt != nil {
		t.Fatalf("saved but not applied = %+v", got)
	}
	if strings.Contains(body, "broken") || strings.Contains(body, `"prod"`) {
		t.Fatalf("env value in body: %s", body)
	}

	created := got.SavedAt.Add(time.Millisecond)
	containers.list = []docker.ContainerState{{Name: application.ContainerName(appA, "nginx:1", ""), Running: true, Created: created}}
	if got, _ = get(); got.Verdict != changeguard.VerdictCannotTell {
		t.Fatalf("no samples since the change = %+v", got)
	}
	for i := 1; i <= 2; i++ {
		if err := f.db.AddRestartEvent(ctx, store.RestartEvent{ServiceName: appA, Container: containers.list[0].Name, At: created.Add(time.Duration(i) * time.Millisecond)}, 50); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ = get(); got.Verdict != changeguard.VerdictSuspect {
		t.Fatalf("crashes after the change = %+v", got)
	}
}
