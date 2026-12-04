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

func TestHubAndPipelineOverview_SwitcherAndAgentScoped(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	ctx := context.Background()
	cookie := loginTestSession(t, rt, db)
	if err := db.UpdateAIControlSettings(ctx, "operate", []string{"dev", "production", "custom"}, "test"); err != nil {
		t.Fatal(err)
	}
	for name, env := range map[string]string{"devapp": "env_dev", "prodapp": "env_production"} {
		seedApp(t, db, name)
		if err := db.SetServiceEnvironment(ctx, name, env); err != nil {
			t.Fatal(err)
		}
	}
	seedOverviewRuns(t, db, []overviewSeed{
		{"p-dev", "devapp", "ci", "push", store.PipelineStatusFailed, "", time.Minute},
		{"p-prod", "prodapp", "ci", "push", store.PipelineStatusFailed, "", 2 * time.Minute},
	})
	seedHubDeploy(t, db, "d-prod", "prodapp", time.Minute)
	token := createTestAgent(t, rt, cookie).Token
	for _, path := range []string{"/api/v1/hub", "/api/v1/pipeline-runs"} {
		code, body := teamDo(t, rt, http.MethodGet, path, "", func(r *http.Request) {
			r.AddCookie(cookie)
			r.Header.Set(scopeTeamHeader, "team-elsewhere")
		})
		if code != http.StatusOK || strings.Contains(body, "devapp") || strings.Contains(body, "prodapp") {
			t.Fatalf("scoped %s = %d %s", path, code, body)
		}
		got := gateDo(rt, http.MethodGet, path, token, "")
		if got.Code != http.StatusOK || !strings.Contains(got.Body.String(), "devapp") || strings.Contains(got.Body.String(), "prodapp") {
			t.Fatalf("agent %s = %d %s", path, got.Code, got.Body.String())
		}
	}
	for want, mutate := range map[string]func(*http.Request){
		`"failed_24h":2`: withCookie(cookie),
		`"failed_24h":0`: func(r *http.Request) { r.AddCookie(cookie); r.Header.Set(scopeTeamHeader, "team-elsewhere") },
		`"failed_24h":1`: func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) },
	} {
		if code, body := teamDo(t, rt, http.MethodGet, "/api/v1/pipelines/summary", "", mutate); code != http.StatusOK || !strings.Contains(body, want) {
			t.Errorf("summary want %s, got %d %s", want, code, body)
		}
	}
}
