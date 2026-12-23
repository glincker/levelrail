package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func getFleetSummary(t *testing.T, rt *Router, req *http.Request) (fleetSummaryResource, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got fleetSummaryResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return got, rec.Body.String()
}

func TestFleetSummaryUnknownCostIsNull(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedNode(t, db, "node_a", "alpha")
	if err := db.SaveDesiredDatabase(context.Background(), store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres}); err != nil {
		t.Fatalf("SaveDesiredDatabase() error = %v", err)
	}
	got, body := getFleetSummary(t, rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/fleet/summary", ""))
	if got.Workloads.Databases != 1 || len(got.Servers) != 2 {
		t.Fatalf("summary = %+v", got)
	}
	c := got.MonthlyCost
	if c == nil || c.Amount != nil || c.UnpricedServers != 2 || got.Servers[0].MonthlyCost != nil {
		t.Errorf("unpriced fleet must report null cost: %s", body)
	}
}

func TestFleetSummaryRestrictedCallerSeesOnlyReadable(t *testing.T) {
	rt, tok, _ := newScopedListFixture(t)
	scoped := func(path string) *http.Request {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		return req
	}
	got, body := getFleetSummary(t, rt, scoped("/api/v1/fleet/summary"))
	if got.ServersVisible || len(got.Servers)+len(got.Clouds)+len(got.Regions) != 0 || got.MonthlyCost != nil {
		t.Errorf("server facts leaked to a caller without root: %s", body)
	}
	canSee, err := rt.appVisibilityFilter(scoped("/"))
	if err != nil {
		t.Fatalf("visibility: %v", err)
	}
	for _, r := range got.Risks {
		if r.ResourceKind == fleetKindApp && !canSee(r.Resource) {
			t.Errorf("risk names a hidden app %q", r.Resource)
		}
	}
	all, err := rt.apps.ListDesiredServices(context.Background())
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if got.Workloads.Apps != len(all)-1 || got.Workloads.Databases != 1 {
		t.Errorf("apps = %d of %d, want hidden apps left out", got.Workloads.Apps, len(all))
	}
}
