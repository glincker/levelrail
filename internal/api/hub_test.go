package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func seedHubDeploy(t *testing.T, db *store.DB, id, app string, age time.Duration) {
	t.Helper()
	seedApp(t, db, app)
	if err := db.SaveDeployAttempt(context.Background(), store.DeployAttempt{
		ID: id, ServiceName: app, Image: "img:v1", Source: store.DeployAttemptSourceManual,
		Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now().UTC().Add(-age),
	}); err != nil {
		t.Fatalf("seed deploy: %v", err)
	}
}

func getHub(t *testing.T, rt *Router, cookie *http.Cookie, query string) hubResponse {
	t.Helper()
	code, body := getOverview(t, rt, cookie, "/api/v1/hub"+query)
	if code != http.StatusOK {
		t.Fatalf("hub status %d: %s", code, body)
	}
	var out hubResponse
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func hubIDs(h hubResponse) []string {
	ids := []string{}
	for _, r := range h.Runs {
		ids = append(ids, r.ID)
	}
	return ids
}

func TestHub_RequiresAuth(t *testing.T) {
	rt, _, _ := newPipelineRouter(t)
	assertRoutesRequireAuth(t, rt, []routeCase{{http.MethodGet, "/api/v1/hub"}})
}

func TestHub_MergesNewestFirstWithFilters(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedOverviewRuns(t, db, []overviewSeed{
		{"p1", "web", "ci", "push", store.PipelineStatusFailed, "", 4 * time.Minute},
		{"p2", "api", "ci", "push", store.PipelineStatusSucceeded, "", 2 * time.Minute},
	})
	seedHubDeploy(t, db, "d1", "web", 3*time.Minute)
	seedHubDeploy(t, db, "d2", "api", 1*time.Minute)

	h := getHub(t, rt, cookie, "")
	if got := hubIDs(h); len(got) != 4 || got[0] != "d2" || got[1] != "p2" || got[2] != "d1" || got[3] != "p1" {
		t.Fatalf("order = %v", got)
	}
	if got := hubIDs(getHub(t, rt, cookie, "?app=web")); len(got) != 2 || got[0] != "d1" || got[1] != "p1" {
		t.Fatalf("app filter = %v", got)
	}
	if got := hubIDs(getHub(t, rt, cookie, "?kind=pipeline&status=failed")); len(got) != 1 || got[0] != "p1" {
		t.Fatalf("status filter = %v", got)
	}
	if got := hubIDs(getHub(t, rt, cookie, "?status=succeeded")); len(got) != 3 {
		t.Fatalf("succeeded should match one pipeline and two ready deploys, got %v", got)
	}
	for _, bad := range []string{"?status=nope", "?kind=x", "?limit=0", "?cursor=zzz"} {
		if code, _ := getOverview(t, rt, cookie, "/api/v1/hub"+bad); code != http.StatusBadRequest {
			t.Fatalf("%s: status %d, want 400", bad, code)
		}
	}
}

func TestHub_Pagination(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedOverviewRuns(t, db, []overviewSeed{
		{"p1", "web", "ci", "push", store.PipelineStatusSucceeded, "", 4 * time.Minute},
		{"p2", "web", "ci", "push", store.PipelineStatusSucceeded, "", 2 * time.Minute},
	})
	seedHubDeploy(t, db, "d1", "web", 3*time.Minute)
	seedHubDeploy(t, db, "d2", "web", 1*time.Minute)

	var all []string
	cursor := ""
	for page := 0; page < 5; page++ {
		h := getHub(t, rt, cookie, "?limit=3&cursor="+cursor)
		all = append(all, hubIDs(h)...)
		if h.NextCursor == "" {
			break
		}
		cursor = h.NextCursor
	}
	want := []string{"d2", "p2", "d1", "p1"}
	if len(all) != len(want) {
		t.Fatalf("paged = %v, want %v", all, want)
	}
	for i := range want {
		if all[i] != want[i] {
			t.Fatalf("paged = %v, want %v", all, want)
		}
	}
}

func TestHub_HidesRowsOfUnreadableApps(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	bootstrapTestAdmin(t, db)
	seedOverviewRuns(t, db, []overviewSeed{
		{"p-prod", "prod", "ci", "push", store.PipelineStatusFailed, "", time.Minute},
		{"p-staging", "staging", "ci", "push", store.PipelineStatusFailed, "", 2 * time.Minute},
	})
	seedHubDeploy(t, db, "d-prod", "prod", 30*time.Second)
	seedHubDeploy(t, db, "d-staging", "staging", 90*time.Second)
	user := storeUserWithAbilitiesForTest(t, db, "reader@example.com", []string{AbilityRead})
	attachTestPolicy(t, db, "deny-prod-read", "Deny", AbilityRead, "app:prod", store.PrincipalTypeUser, user.ID)
	cookie := sessionCookieForTest(t, rt, user.ID)

	h := getHub(t, rt, cookie, "")
	for _, r := range h.Runs {
		if r.App == "prod" {
			t.Fatalf("row %s of an unreadable app leaked: %+v", r.ID, r)
		}
	}
	if got := hubIDs(h); len(got) != 2 || got[0] != "d-staging" || got[1] != "p-staging" {
		t.Fatalf("rows = %v, want only staging", got)
	}
	if got := hubIDs(getHub(t, rt, cookie, "?app=prod")); len(got) != 0 {
		t.Fatalf("filtering by the denied app returned %v", got)
	}
}

func TestHub_NodesNeedReadAbility(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	bootstrapTestAdmin(t, db)
	reader := storeUserWithAbilitiesForTest(t, db, "r@example.com", []string{AbilityRead})
	h := getHub(t, rt, sessionCookieForTest(t, rt, reader.ID), "")
	if len(h.Nodes) == 0 || h.Nodes[0].Kind != "control_plane" {
		t.Fatalf("a reader should see the control plane card, got %+v", h.Nodes)
	}
	deployer := storeUserWithAbilitiesForTest(t, db, "d@example.com", []string{AbilityDeploy})
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/hub", nil)
	req.AddCookie(sessionCookieForTest(t, rt, deployer.ID))
	if got, err := rt.hubNodes(req, hubqAccess{}); err != nil || len(got) != 0 {
		t.Fatalf("a caller without read saw nodes: %+v", got)
	}
}
