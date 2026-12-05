package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/incident"
	"github.com/glincker/levelrail/internal/store"
)

func TestAlertIncident_HiddenFromCallerWithoutAppRead(t *testing.T) {
	f := newTeamFixture(t)
	f.rt.SetIncidents(f.db, 64)
	ctx := context.Background()
	for id, app := range map[string]string{"inca": appA, "incb": appB} {
		in := store.InternalStatusIncident{
			StatusIncident:         store.StatusIncident{ID: id, Kind: "incident", Title: "T " + app, Status: "investigating", Impact: "major", StartsAt: time.Now().UTC()},
			StatusIncidentInternal: store.StatusIncidentInternal{Source: incidentSourceAlert, SourceRef: incident.AlertRef("r-"+id, app), InternalState: store.IncidentStateTriggered},
		}
		if err := f.db.CreateInternalStatusIncident(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	u, err := f.rt.createLocalUserInTeam(ctx, "member@default.test", "", teamMatrixPassword, []string{AbilityRead, AbilityReadSensitive}, store.DefaultTeamID, store.TeamRoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil)
		req.AddCookie(sessionCookieForTest(t, f.rt, u.ID))
		rec := httptest.NewRecorder()
		f.rt.Handler().ServeHTTP(rec, req)
		return rec
	}
	if rec := get("/api/v1/incidents/incb"); rec.Code != http.StatusNotFound {
		t.Errorf("other team incident = %d %s", rec.Code, rec.Body)
	}
	if body := get("/api/v1/incidents").Body.String(); strings.Contains(body, appB) {
		t.Errorf("list leaks another team's app: %s", body)
	}
}
