package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestIncidentChangeTimeline_DefaultTeamMemberSeesNoOtherTeam(t *testing.T) {
	f := newTeamFixture(t)
	f.rt.SetIncidents(f.db, 64)
	seedInternalIncident(t, f.db, "intid1")
	ctx := context.Background()
	for _, app := range []string{appA, appB} {
		if err := f.db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "dep-" + app, ServiceName: app, Image: "img:v2", Source: "api", Status: "succeeded", StartedAt: time.Now().UTC().Add(-90 * time.Minute)}); err != nil {
			t.Fatal(err)
		}
	}
	abilities := []string{AbilityRead, AbilityReadSensitive}
	u, err := f.rt.createLocalUserInTeam(ctx, "member@default.test", "", teamMatrixPassword, abilities, store.DefaultTeamID, store.TeamRoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/incidents/intid1/timeline", nil)
	req.AddCookie(sessionCookieForTest(t, f.rt, u.ID))
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("timeline = %d %s", rec.Code, rec.Body)
	}
	if body := rec.Body.String(); strings.Contains(body, appB) {
		t.Errorf("a default team member sees another team's app: %s", body)
	}
}
