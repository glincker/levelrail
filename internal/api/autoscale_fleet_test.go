package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/autoscale"
	"github.com/glincker/levelrail/internal/store"
)

func TestFleetAutoscale_MatchesPerAppRouteAndHidesOtherTeams(t *testing.T) {
	t.Parallel()
	f := newTeamFixture(t)
	now := time.Now()
	for _, app := range []string{appA, appB} {
		pol := autoscale.Policy{App: app, MinReplicas: 1, MaxReplicas: 4, Metric: autoscale.MetricCPUPercent, Target: 60}.Normalize()
		if err := f.db.SaveAutoscalePolicy(context.Background(), pol, autoscale.Event{App: app, Kind: autoscale.EventConfigured, At: now}, now); err != nil {
			t.Fatal(err)
		}
	}
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		f.rt.Handler().ServeHTTP(rec, authedRequest(t, f.cookies[store.TeamRoleOwner], http.MethodGet, path, ""))
		return rec
	}

	rec := get("/api/v1/apps-autoscale")
	if rec.Code != http.StatusOK {
		t.Fatalf("fleet = %d: %s", rec.Code, rec.Body.String())
	}
	var got struct {
		Apps map[string]json.RawMessage `json:"apps"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Apps) != 1 || got.Apps[appA] == nil {
		t.Fatalf("want only %s, got %s", appA, rec.Body.String())
	}
	single := get("/api/v1/apps/" + appA + "/autoscale")
	if want := strings.TrimSpace(single.Body.String()); string(got.Apps[appA]) != want {
		t.Fatalf("fleet = %s\nper app = %s", got.Apps[appA], want)
	}
}

func TestFleetAutoscale_MarksAnUnreadableAppAndKeepsTheRest(t *testing.T) {
	t.Parallel()
	f := newTeamFixture(t)
	now := time.Now()
	for _, app := range []string{appA, appB} {
		pol := autoscale.Policy{App: app, MinReplicas: 1, MaxReplicas: 4, Metric: autoscale.MetricCPUPercent, Target: 60}.Normalize()
		if err := f.db.SaveAutoscalePolicy(context.Background(), pol, autoscale.Event{App: app, Kind: autoscale.EventConfigured, At: now}, now); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.db.ExecContext(context.Background(), `UPDATE app_autoscale_events SET current = 'x' WHERE app_name = ?`, appA); err != nil {
		t.Fatal(err)
	}
	admin := loginTestSession(t, f.rt, f.db)
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, authedRequest(t, admin, http.MethodGet, "/api/v1/apps-autoscale", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("fleet = %d: %s", rec.Code, rec.Body.String())
	}
	var got fleetAutoscaleResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Apps[appA].Condition.Reason != reasonStatusUnavailable || got.Apps[appB].Condition.Reason != autoscale.ReasonPending {
		t.Fatalf("fleet = %s", rec.Body.String())
	}
}
