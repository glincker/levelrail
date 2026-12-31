package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func enableRiskyProjects(t *testing.T, rt *Router, ids string) {
	t.Helper()
	if _, err := rt.runtimeSettings.Set(context.Background(), runtimesettings.KeyApprovalsRiskyProjects, json.RawMessage(ids), "test"); err != nil {
		t.Fatal(err)
	}
}

// seedSecondApprovalFixture puts web in an unprotected production environment whose project holds deploys for approval.
func seedSecondApprovalFixture(t *testing.T, rt *Router, db *store.DB) {
	t.Helper()
	seedProtectedDeployFixture(t, db)
	if err := db.SetEnvironmentProtected(context.Background(), "env_prod", false); err != nil {
		t.Fatal(err)
	}
	enableRiskyProjects(t, rt, `["proj_1"]`)
}

func pendingApprovals(t *testing.T, db *store.DB, action string) []store.DeployApproval {
	t.Helper()
	all, err := db.ListDeployApprovals(context.Background(), store.DeployApprovalStatusPending, "")
	if err != nil {
		t.Fatal(err)
	}
	var out []store.DeployApproval
	for _, a := range all {
		if a.Action == action {
			out = append(out, a)
		}
	}
	return out
}

func TestRiskyApprovals_ProductionDeployGate(t *testing.T) {
	tests := []struct {
		name        string
		setting     string
		wantPending int
	}{
		{"opted in project waits for approval", `["proj_1"]`, 1},
		{"other project deploys normally", `["proj_other"]`, 0},
		{"setting empty deploys normally", `[]`, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			requester := loginTestSession(t, rt, db)
			seedProtectedDeployFixture(t, db)
			// Unprotected, so only the risky setting can hold the deploy.
			if err := db.SetEnvironmentProtected(context.Background(), "env_prod", false); err != nil {
				t.Fatal(err)
			}
			enableRiskyProjects(t, rt, tc.setting)
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, requester, http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"levelrail/web:2","confirm":true}`))
			var res deployTriggerResult
			_ = json.Unmarshal(rec.Body.Bytes(), &res)
			held := rec.Code == http.StatusAccepted && res.PendingApproval != nil
			if held != (tc.wantPending == 1) {
				t.Fatalf("deploy = %d %s, held = %v", rec.Code, rec.Body.String(), held)
			}
			if got := len(pendingApprovals(t, db, store.DeployApprovalActionDeploy)); got != tc.wantPending {
				t.Fatalf("pending deploy approvals = %d, want %d", got, tc.wantPending)
			}
			if held {
				svc, err := db.GetDesiredService(context.Background(), "web")
				if err != nil || svc.Image != "levelrail/web:1" {
					t.Fatalf("held deploy changed the app: %+v, %v", svc, err)
				}
			}
		})
	}
}

func TestRiskyApprovals_RestoreWaitsAndReplaysOnce(t *testing.T) {
	// This router has a secrets manager, which restoring an app needs.
	rt, db, _, requester := newSecretsRestoreRouter(t)
	seedProtectedDeployFixture(t, db)
	ctx := context.Background()
	if err := db.SetEnvironmentProtected(ctx, "env_prod", false); err != nil {
		t.Fatal(err)
	}
	// Delete first with the gate off, so only the restore is under test.
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, requester, http.MethodDelete, "/api/v1/apps/web", ""))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	enableRiskyProjects(t, rt, `["proj_1"]`)
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, requester, http.MethodPost, "/api/v1/recently-deleted/app/web/restore", `{"confirm":"web"}`))
	var res deployTriggerResult
	if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &res) != nil || res.PendingApproval == nil {
		t.Fatalf("restore = %d %s", rec.Code, rec.Body.String())
	}
	if res.PendingApproval.Action != store.DeployApprovalActionRestoreApp {
		t.Fatalf("action = %q, want restore_app", res.PendingApproval.Action)
	}
	if _, err := db.GetDesiredService(ctx, "web"); err == nil {
		t.Fatal("app must stay deleted until approved")
	}
	approver := storeUserWithAbilitiesForTest(t, db, "approver@example.com", []string{AbilityRead, AbilityDeploy})
	cookie := sessionCookieForTest(t, rt, approver.ID)
	grantApprovalStepUp(t, rt, cookie, "web")
	path := "/api/v1/deploy-approvals/" + res.PendingApproval.ID + "/approve"
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, path, ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("approve = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := db.GetDesiredService(ctx, "web"); err != nil {
		t.Fatalf("approved restore must bring the app back: %v", err)
	}
	if got := len(pendingApprovals(t, db, store.DeployApprovalActionRestoreApp)); got != 0 {
		t.Fatalf("pending restore approvals after approve = %d", got)
	}
	// A second approve must not replay the restore.
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, path, ""))
	if rec.Code < 400 {
		t.Fatalf("second approve = %d, want an error", rec.Code)
	}
}

func TestRiskyApprovals_DeleteWaitsForSecondAdmin(t *testing.T) {
	rt, db := newTestRouter(t)
	requester := loginTestSession(t, rt, db)
	seedProtectedDeployFixture(t, db)
	ctx := context.Background()
	if err := db.SetEnvironmentProtected(ctx, "env_prod", false); err != nil {
		t.Fatal(err)
	}
	// Off by default: no gate, so the setting is what turns it on.
	if _, err := rt.runtimeSettings.Set(ctx, runtimesettings.KeyApprovalsRiskyProjects, json.RawMessage(`["proj_1"]`), "test"); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, requester, http.MethodDelete, "/api/v1/apps/web", ""))
	var res deployTriggerResult
	if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &res) != nil || res.PendingApproval == nil {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := db.GetDesiredService(ctx, "web"); err != nil {
		t.Fatalf("app must survive until approved: %v", err)
	}
	approver := storeUserWithAbilitiesForTest(t, db, "approver@example.com", []string{AbilityRead, AbilityDeploy})
	approverCookie := sessionCookieForTest(t, rt, approver.ID)
	grantApprovalStepUp(t, rt, approverCookie, "web")
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, approverCookie, http.MethodPost, "/api/v1/deploy-approvals/"+res.PendingApproval.ID+"/approve", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("approve = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := db.GetDesiredService(ctx, "web"); err == nil {
		t.Fatal("approved delete must remove the app")
	}
}

// One person asking again from the CLI must not file a second request; another person still does.
func TestRiskyApprovals_SamePersonSessionAndTokenShareOneRequest(t *testing.T) {
	rt, db, cookie := riskyWebRouter(t)
	ctx := context.Background()
	enableRiskyProjects(t, rt, `["proj_1"]`)
	del := func(req *http.Request) string {
		t.Helper()
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		var res deployTriggerResult
		if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &res) != nil || res.PendingApproval == nil {
			t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
		}
		return res.PendingApproval.ID
	}
	first := del(authedRequest(t, cookie, http.MethodDelete, "/api/v1/apps/web", ""))
	rows := pendingApprovals(t, db, store.DeployApprovalActionDeleteApp)
	if len(rows) != 1 || rows[0].RequesterUserID == "" {
		t.Fatalf("pending = %+v", rows)
	}
	abilities := []string{AbilityRead, AbilityWrite, AbilityDeploy}
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "own-cli", Name: "own-cli", TokenHash: hashToken("tok-fake"), Abilities: abilities, OwnerUserID: rows[0].RequesterUserID}); err != nil {
		t.Fatal(err)
	}
	if got := del(bearerRequest(http.MethodDelete, "/api/v1/apps/web", "", "tok-fake")); got != first {
		t.Fatalf("token request = %s, want the pending %s", got, first)
	}
	other := storeUserWithAbilitiesForTest(t, db, "other@example.com", abilities)
	if got := del(authedRequest(t, sessionCookieForTest(t, rt, other.ID), http.MethodDelete, "/api/v1/apps/web", "")); got == first {
		t.Fatal("another person must get their own request")
	}
	if got := len(pendingApprovals(t, db, store.DeployApprovalActionDeleteApp)); got != 2 {
		t.Fatalf("pending delete approvals = %d, want 2", got)
	}
}

// riskyWebRouter has app "web" in the unprotected production environment of an opted-in project.
func riskyWebRouter(t *testing.T) (*Router, *store.DB, *http.Cookie) {
	t.Helper()
	db := openTestDB(t)
	gb := newGateBuilder()
	t.Cleanup(func() { close(gb.stop) })
	rt := NewRouter(nil, testBrand(), db, WithBuilder(gb), WithDeploySafety(db, nil))
	rt.fetch = newFakeFetch(t.TempDir(), nil).fetch
	cookie := loginTestSession(t, rt, db)
	seedProtectedDeployFixture(t, db)
	if err := db.SetEnvironmentProtected(context.Background(), "env_prod", false); err != nil {
		t.Fatal(err)
	}
	return rt, db, cookie
}

func TestRiskyApprovals_EveryDeployPathWaits(t *testing.T) {
	rt, db, cookie := riskyWebRouter(t)
	ctx := context.Background()
	enableRiskyProjects(t, rt, `["proj_1"]`)

	rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/builds", `{"build":{"type":"image","image":"nginx:1"}}`))
	if rec.Code != http.StatusConflict {
		t.Errorf("image build = %d %s, want 409", rec.Code, rec.Body.String())
	}
	if _, resp := bulkCall(t, rt, cookie, `{"action":"redeploy","names":["web"]}`); resp.Counts[bulkStatusSkipped] != 1 {
		t.Errorf("bulk redeploy = %+v, want skipped", resp)
	}
	handled, status, msg := rt.holdIfProtected(ctx, "web", deploy.HeldRequest{Kind: deploy.HeldKindGit, CommitSHA: "abc"}, "web:abc", store.DeployAttemptSourceWebhook, SystemApprovalActor)
	if !handled || status != http.StatusAccepted {
		t.Errorf("automatic deploy = %v %d %q, want held", handled, status, msg)
	}
	rec = serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/environment", `{"environment_id":""}`))
	if rec.Code != http.StatusAccepted || len(pendingApprovals(t, db, store.DeployApprovalActionMoveApp)) != 1 {
		t.Errorf("move out = %d %s, want a pending approval", rec.Code, rec.Body.String())
	}
	if svc, err := db.GetDesiredService(ctx, "web"); err != nil || svc.Image != "levelrail/web:1" || svc.EnvironmentID != "env_prod" {
		t.Errorf("app changed without approval: %+v, %v", svc, err)
	}
}

func TestRiskyApprovals_QueuedDeployIsRecheckedAtStart(t *testing.T) {
	rt, db, _ := riskyWebRouter(t)
	ctx := context.Background()
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	id, err := rt.saveQueuedDeploy(ctx, *svc, store.DeployAttemptSourceManual, "web:abc", deploy.HeldRequest{Kind: deploy.HeldKindGit, CommitSHA: "abc"})
	if err != nil {
		t.Fatal(err)
	}
	enableRiskyProjects(t, rt, `["proj_1"]`)
	rt.buildStartMu.Lock()
	started := rt.startQueued(ctx)
	rt.buildStartMu.Unlock()
	if a := attemptStatus(t, db, id); len(started) != 0 || a.Status != store.DeployAttemptStatusCanceled {
		t.Fatalf("started = %d, attempt = %+v, want canceled", len(started), a)
	}
}

func TestRiskyApprovals_UnreadableListHolds(t *testing.T) {
	rt, _, _ := riskyWebRouter(t)
	t.Setenv("APP_APPROVALS_RISKY_PROJECTS", "")
	env := store.Environment{ID: "env_prod", ProjectID: "proj_1", Name: "production"}
	if rt.deployNeedsApproval(context.Background(), env) {
		t.Fatal("an empty list must not hold")
	}
	closed := openTestDB(t)
	_ = closed.Close()
	rt.runtimeSettings = runtimesettings.New(closed, nil)
	if !rt.deployNeedsApproval(context.Background(), env) {
		t.Fatal("an unreadable list must hold the deploy")
	}
}
