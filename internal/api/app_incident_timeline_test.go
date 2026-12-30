package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/incident"
	"github.com/glincker/levelrail/internal/store"
)

func TestIncidentTimeline_SortedWithFirstFailureAsProbableCause(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	now := time.Now().UTC()
	for _, a := range []store.DeployAttempt{
		{ID: "da_new", ServiceName: "web", Image: "web:2", Status: store.DeployAttemptStatusFailed, StartedAt: now.Add(-10 * time.Minute)},
		{ID: "da_old", ServiceName: "web", Image: "web:1", Status: store.DeployAttemptStatusSucceeded, StartedAt: now.Add(-90 * time.Minute)},
		{ID: "da_out", ServiceName: "web", Image: "web:0", Status: store.DeployAttemptStatusSucceeded, StartedAt: now.Add(-48 * time.Hour)},
	} {
		if err := db.SaveDeployAttempt(t.Context(), a); err != nil {
			t.Fatal(err)
		}
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/incident-timeline?from=6h", ""))
	var res struct {
		Entries       []incident.TimelineEntry `json:"entries"`
		ProbableCause *incident.TimelineEntry  `json:"probable_cause"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &res) != nil {
		t.Fatalf("timeline = %d %s", rec.Code, rec.Body.String())
	}
	if len(res.Entries) != 2 || res.Entries[0].Detail != "web:1" || res.ProbableCause == nil || res.ProbableCause.Detail != "web:2" {
		t.Fatalf("entries = %+v probable = %+v", res.Entries, res.ProbableCause)
	}
}

func TestIncidentTimeline_HealthyAppHasNoProbableCause(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	if err := db.SaveDeployAttempt(t.Context(), store.DeployAttempt{ID: "da_ok", ServiceName: "web", Image: "web:1", Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now().UTC().Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/incident-timeline", ""))
	var res incidentTimelineResponse
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &res) != nil {
		t.Fatalf("timeline = %d %s", rec.Code, rec.Body.String())
	}
	if len(res.Entries) != 1 || res.ProbableCause != nil {
		t.Fatalf("entries = %+v probable = %+v", res.Entries, res.ProbableCause)
	}
}

type brokenAppLookup struct{ AppStore }

func (brokenAppLookup) GetDesiredService(context.Context, string) (*store.DesiredService, error) {
	return nil, errors.New("lookup broke")
}

func TestIncidentTimeline_LookupErrors(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	get := func() int {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/ghost/incident-timeline", ""))
		return rec.Code
	}
	if code := get(); code != http.StatusNotFound {
		t.Errorf("missing app = %d, want 404", code)
	}
	rt.apps = brokenAppLookup{rt.apps}
	if code := get(); code != http.StatusInternalServerError {
		t.Errorf("failed lookup = %d, want 500", code)
	}
}
