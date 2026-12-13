package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/incident"
	"github.com/glincker/levelrail/internal/store"
)

func TestIncidentTimeline_SortedWithEarliestAsProbableCause(t *testing.T) {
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
	if len(res.Entries) != 2 || res.Entries[0].Detail != "web:1" || res.ProbableCause == nil || res.ProbableCause.Detail != "web:1" {
		t.Fatalf("entries = %+v probable = %+v", res.Entries, res.ProbableCause)
	}
}
