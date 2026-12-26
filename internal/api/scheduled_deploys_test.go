package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/scheduledeploy"
	"github.com/glincker/levelrail/internal/store"
)

func TestScheduledDeployRoutes_RequireAuth(t *testing.T) {
	rt, _ := newTestRouter(t)
	assertRoutesRequireAuth(t, rt, []routeCase{
		{http.MethodPost, "/api/v1/apps/web/scheduled-deploys"},
		{http.MethodGet, "/api/v1/apps/web/scheduled-deploys"},
		{http.MethodGet, "/api/v1/apps/web/scheduled-deploys/sdep_1"},
		{http.MethodDelete, "/api/v1/apps/web/scheduled-deploys/sdep_1"},
	})
}

func TestScheduledDeployCRUD(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	at := time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)

	do := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		return rec
	}

	bad := []struct{ name, body string }{
		{"neither", `{"run_at":"` + at + `"}`},
		{"both", `{"run_at":"` + at + `","image":"a:1","ref":"main"}`},
		{"bad image", `{"run_at":"` + at + `","image":"Not Valid"}`},
		{"past", `{"run_at":"2020-01-01T00:00:00Z","image":"a:1"}`},
		{"not a time", `{"run_at":"soon","image":"a:1"}`},
		{"ref without git source", `{"run_at":"` + at + `","ref":"main"}`},
	}
	for _, tc := range bad {
		if rec := do(http.MethodPost, "/api/v1/apps/web/scheduled-deploys", tc.body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400 (%s)", tc.name, rec.Code, rec.Body.String())
		}
	}
	if rec := do(http.MethodPost, "/api/v1/apps/missing/scheduled-deploys", `{"run_at":"`+at+`","image":"a:1"}`); rec.Code != http.StatusNotFound {
		t.Errorf("missing app status = %d, want 404", rec.Code)
	}

	rec := do(http.MethodPost, "/api/v1/apps/web/scheduled-deploys", `{"run_at":"`+at+`","image":"img:v2"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d: %s", rec.Code, rec.Body.String())
	}
	var created scheduledDeployResource
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.Status != "pending" || created.Kind != "image" {
		t.Fatalf("created = %+v, %v", created, err)
	}

	seedGitSourceForSchedule(t, db)
	if rec := do(http.MethodPost, "/api/v1/apps/web/scheduled-deploys", `{"run_at":"`+at+`","ref":"main"}`); rec.Code != http.StatusCreated {
		t.Fatalf("git create status = %d: %s", rec.Code, rec.Body.String())
	}

	var list []scheduledDeployResource
	rec = do(http.MethodGet, "/api/v1/apps/web/scheduled-deploys?status=pending", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list) != 2 {
		t.Fatalf("list = %d, %v: %s", len(list), err, rec.Body.String())
	}
	if rec := do(http.MethodGet, "/api/v1/apps/web/scheduled-deploys?limit=0", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("limit=0 status = %d, want 400", rec.Code)
	}
	if rec := do(http.MethodGet, "/api/v1/apps/web/scheduled-deploys/"+created.ID, ""); rec.Code != http.StatusOK {
		t.Errorf("get status = %d", rec.Code)
	}
	if rec := do(http.MethodGet, "/api/v1/apps/web/scheduled-deploys/nope", ""); rec.Code != http.StatusNotFound {
		t.Errorf("get unknown status = %d, want 404", rec.Code)
	}

	rec = do(http.MethodDelete, "/api/v1/apps/web/scheduled-deploys/"+created.ID, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"canceled"`) {
		t.Fatalf("cancel = %d: %s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodDelete, "/api/v1/apps/web/scheduled-deploys/"+created.ID, ""); rec.Code != http.StatusConflict {
		t.Errorf("second cancel status = %d, want 409", rec.Code)
	}
}

func TestScheduledDeployRechecksRequester(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	seedApp(t, db, "web")
	reader := storeUserWithAbilitiesForTest(t, db, "reader@example.com", []string{AbilityRead})
	denied := storeUserWithAbilitiesForTest(t, db, "denied@example.com", []string{AbilityRead, AbilityDeploy})
	attachTestPolicy(t, db, "deny-web", "Deny", AbilityDeploy, "app:web", store.PrincipalTypeUser, denied.ID)
	for _, tc := range []struct{ name, actorType, actor, want string }{
		{"lost deploy", store.PrincipalTypeUser, reader.ID, requesterLostDeployReason},
		{"explicit deny", store.PrincipalTypeUser, denied.ID, requesterLostDeployReason},
		{"deleted user", store.PrincipalTypeUser, "user_gone", requesterLostDeployReason},
		{"removed token", store.PrincipalTypeToken, "tok_gone", requesterLostDeployReason},
		{"not recorded", "", "", "not recorded"},
	} {
		for _, kind := range []string{store.ScheduledDeployKindImage, store.ScheduledDeployKindGit} {
			t.Run(tc.name+" "+kind, func(t *testing.T) {
				d := store.ScheduledDeploy{ID: "sdep_1", ServiceName: "web", Kind: kind, Image: "img:v2", Ref: "main", CreatedByType: tc.actorType, CreatedBy: tc.actor}
				if _, err := rt.ExecuteScheduledDeploy(ctx, d); err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Errorf("err = %v, want %q", err, tc.want)
				}
			})
		}
	}
	if got := imageOf(t, db, "web"); got != "img:v1" {
		t.Errorf("app runs %s, want it untouched", got)
	}
}

func TestScheduledDeployRunsForAnAgentWithinItsReach(t *testing.T) {
	rt, db, _, agentID, token := deployCapFixture(t, store.AgentOnExceedHold)
	ctx := context.Background()
	// The app is outside production, so no production approval is needed.
	if err := db.SetAgentProductionApproval(ctx, agentID, ""); err != nil {
		t.Fatal(err)
	}
	rec, err := rt.lookupBearerToken(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	d := store.ScheduledDeploy{ID: "sdep_1", ServiceName: "devapp", Kind: store.ScheduledDeployKindImage, Image: "img:v2",
		CreatedByType: store.PrincipalTypeToken, CreatedBy: rec.ID, CreatedByName: rec.Name}
	if _, err := rt.ExecuteScheduledDeploy(ctx, d); err != nil || imageOf(t, db, "devapp") != "img:v2" {
		t.Fatalf("run = %v, app runs %s; want img:v2", err, imageOf(t, db, "devapp"))
	}
	if err := db.RevokeAPIToken(ctx, rec.ID); err != nil {
		t.Fatal(err)
	}
	attempts, err := db.ListDeployAttempts(ctx, "devapp")
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range attempts {
		if a.Status == store.DeployAttemptStatusRunning {
			if err := db.FinishDeployAttempt(ctx, a.ID, store.DeployAttemptStatusSucceeded, time.Now(), ""); err != nil {
				t.Fatal(err)
			}
		}
	}
	d.Image = "img:v3"
	if _, err := rt.ExecuteScheduledDeploy(ctx, d); err == nil || !strings.Contains(err.Error(), requesterLostDeployReason) {
		t.Fatalf("revoked token err = %v", err)
	}
}

// seedDeployOnlyToken puts web into an open environment and returns a token that holds deploy and nothing else.
func seedDeployOnlyToken(t *testing.T, db *store.DB) string {
	t.Helper()
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "shop", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_shop", ProjectID: "proj_1", Name: "shop-dev", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, "web", "env_shop"); err != nil {
		t.Fatal(err)
	}
	return seedApproverToken(t, db, "tok_deploy", []string{AbilityDeploy})
}

func TestDeployOnlyTokenScheduledDeployRuns(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	seedApp(t, db, "web")
	seedApp(t, db, "source")
	token := seedDeployOnlyToken(t, db)
	at := time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)
	rec := serve(rt, bearerRequest(http.MethodPost, "/api/v1/apps/web/scheduled-deploys", `{"run_at":"`+at+`","image":"img:v2"}`, token))
	var created scheduledDeployResource
	if err := json.Unmarshal(rec.Body.Bytes(), &created); rec.Code != http.StatusCreated || err != nil {
		t.Fatalf("create = %d %s, %v", rec.Code, rec.Body.String(), err)
	}
	d, err := db.GetScheduledDeploy(ctx, "web", created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rt.ExecuteScheduledDeploy(ctx, *d); err != nil || imageOf(t, db, "web") != "img:v2" {
		t.Fatalf("run = %v, app runs %s; want img:v2", err, imageOf(t, db, "web"))
	}

	// A promote and its undo still need to read the environment.
	for name, a := range map[string]store.DeployApproval{
		"promote":                     {SourceServiceName: "source", EnvironmentID: "env_shop"},
		"promote without environment": {SourceServiceName: "source"},
		"undo":                        {EnvironmentID: "env_shop"},
	} {
		a.ServiceName, a.Action = "web", store.DeployApprovalActionPromote
		a.RequestedByType, a.RequestedBy = store.PrincipalTypeToken, "tok_deploy"
		if ok, err := rt.approvalRequesterMayStillRun(ctx, a); err != nil || ok {
			t.Errorf("%s = %v, %v; want refused", name, ok, err)
		}
	}

	if _, err := db.ExecContext(ctx, `UPDATE api_tokens SET expires_at = ? WHERE id = ?`, "2020-01-01T00:00:00Z", "tok_deploy"); err != nil {
		t.Fatal(err)
	}
	if ok, err := rt.requesterMayStillDeploy(ctx, "web", store.PrincipalTypeToken, "tok_deploy", true, false); err != nil || ok {
		t.Errorf("expired token = %v, %v; want refused", ok, err)
	}
}

func TestScheduledDeployOnBusyAppReportsBusy(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	seedApp(t, db, "web")
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "dep_1", ServiceName: "web", Image: "img:v2", Source: store.DeployAttemptSourceWebhook,
		Status: store.DeployAttemptStatusRunning, StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	d := store.ScheduledDeploy{ID: "sdep_1", ServiceName: "web", Kind: store.ScheduledDeployKindImage, Image: "img:v3"}
	if _, err := rt.ExecuteScheduledDeploy(ctx, d); !errors.Is(err, scheduledeploy.ErrBusy) {
		t.Fatalf("err = %v, want ErrBusy", err)
	}
}
