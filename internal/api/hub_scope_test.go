package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestBuildRunnersAndHub_LastBuildScopedToCaller(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	rt.buildPerf = db
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "secretapp")
	if err := db.RecordBuildRun(context.Background(), store.BuildRun{App: "secretapp", Tag: "t", StartedAt: time.Now().UTC(), Status: "succeeded"}); err != nil {
		t.Fatalf("seed build run: %v", err)
	}
	for _, path := range []string{"/api/v1/builds/runners", "/api/v1/hub?kind=pipeline"} {
		code, body := teamDo(t, rt, http.MethodGet, path, "", withCookie(cookie))
		if code != http.StatusOK || !strings.Contains(body, "secretapp") {
			t.Fatalf("unscoped %s = %d %s", path, code, body)
		}
		code, body = teamDo(t, rt, http.MethodGet, path, "", func(r *http.Request) {
			r.AddCookie(cookie)
			r.Header.Set(scopeTeamHeader, "team-elsewhere")
		})
		if code != http.StatusOK || strings.Contains(body, "secretapp") || strings.Contains(body, "last_build") {
			t.Fatalf("scoped %s = %d %s", path, code, body)
		}
	}
}

func TestHubQueue_CapAppliesAfterVisibility(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	bootstrapTestAdmin(t, db)
	seedApp(t, db, "hidden")
	seedApp(t, db, "web")
	now := time.Now().UTC()
	save := func(id, app string, at time.Time) {
		if err := db.SaveDeployAttempt(context.Background(), store.DeployAttempt{ID: id, ServiceName: app, Image: "i:1",
			Source: store.DeployAttemptSourceManual, Status: store.DeployAttemptStatusAwaitingApproval, StartedAt: at, QueuedAt: &at}); err != nil {
			t.Fatalf("save attempt: %v", err)
		}
	}
	for i := range hubqMaxActiveRows + 1 {
		save(fmt.Sprintf("h%d", i), "hidden", now.Add(-time.Hour))
	}
	save("mine", "web", now)
	seedOverviewRuns(t, db, []overviewSeed{
		{"r-hidden", "hidden", "ci", "push", store.PipelineStatusQueued, store.HoldPending, time.Hour},
		{"r-web", "web", "ci", "push", store.PipelineStatusQueued, store.HoldPending, time.Minute},
	})
	user := storeUserWithAbilitiesForTest(t, db, "scoped@example.com", []string{AbilityRead})
	attachTestPolicy(t, db, "deny-hidden", "Deny", AbilityRead, "app:hidden", store.PrincipalTypeUser, user.ID)

	code, body := getOverview(t, rt, sessionCookieForTest(t, rt, user.ID), "/api/v1/hub/queue")
	if code != http.StatusOK {
		t.Fatalf("status %d: %s", code, body)
	}
	var res hubqQueueResponse
	if err := json.Unmarshal(body, &res); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(res.Items) != 2 || res.Truncated || strings.Contains(string(body), "hidden") {
		t.Fatalf("scoped queue = %s", body)
	}
}
