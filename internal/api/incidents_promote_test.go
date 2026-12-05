package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/incident"
	"github.com/glincker/levelrail/internal/statuspage"
	"github.com/glincker/levelrail/internal/store"
)

type promoteRules struct{ AlertRules }

func (promoteRules) GetRule(_ context.Context, id string) (*alerting.Rule, error) {
	return &alerting.Rule{ID: id, Name: "disk", ResourceID: "service:" + appB}, nil
}

func TestIncidents_PromoteNeedsRuleSight(t *testing.T) {
	f := newTeamFixture(t)
	f.rt.SetIncidents(f.db, 64)
	f.rt.alertRules = promoteRules{}
	ctx := context.Background()
	u, err := f.rt.createLocalUserInTeam(ctx, "promo@default.test", "", teamMatrixPassword, []string{AbilityRead, AbilityWrite}, store.DefaultTeamID, store.TeamRoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/incidents", strings.NewReader(`{"source":"alert","rule_id":"r1"}`))
	req.AddCookie(sessionCookieForTest(t, f.rt, u.ID))
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("promote of another team's rule = %d %s", rec.Code, rec.Body)
	}
}

func TestIncidents_PromoteRefusesOpenAutoIncident(t *testing.T) {
	rt, db, cookie := newStatusRouter(t, 100)
	rt.SetIncidents(db, 64)
	rt.alertRules = promoteRules{}
	in := store.InternalStatusIncident{
		StatusIncident:         store.StatusIncident{ID: "auto1", Kind: statuspage.IncidentKind, Title: "auto", Status: "investigating", Impact: "none", StartsAt: time.Now().UTC()},
		StatusIncidentInternal: store.StatusIncidentInternal{Source: incidentSourceAlert, SourceRef: incident.AlertRef("r1", appB), InternalState: store.IncidentStateTriggered},
	}
	if err := db.CreateInternalStatusIncident(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/incidents", `{"source":"alert","rule_id":"r1"}`); rec.Code != http.StatusConflict {
		t.Fatalf("promote over auto incident = %d %s", rec.Code, rec.Body.String())
	}
	if rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/incidents", `{"source":"alert","rule_id":"r2"}`); rec.Code != http.StatusCreated {
		t.Fatalf("promote other rule = %d %s", rec.Code, rec.Body.String())
	}
}
