package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func TestRiskyApprovals_DeleteRefusedForRecreatedApp(t *testing.T) {
	rt, db := newTestRouter(t)
	requester := loginTestSession(t, rt, db)
	seedSecondApprovalFixture(t, rt, db)
	ctx := context.Background()

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, requester, http.MethodDelete, "/api/v1/apps/web", ""))
	var res deployTriggerResult
	if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &res) != nil || res.PendingApproval == nil {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	if err := db.DeleteDesiredService(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "levelrail/other:1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, "web", "env_prod"); err != nil {
		t.Fatal(err)
	}

	approver := storeUserWithAbilitiesForTest(t, db, "approver@example.com", []string{AbilityRead, AbilityDeploy})
	cookie := sessionCookieForTest(t, rt, approver.ID)
	grantApprovalStepUp(t, rt, cookie, "web")
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/deploy-approvals/"+res.PendingApproval.ID+"/approve", ""))
	if rec.Code != http.StatusConflict {
		t.Fatalf("approve = %d %s, want 409", rec.Code, rec.Body.String())
	}
	if _, err := db.GetDesiredService(ctx, "web"); err != nil {
		t.Fatalf("the new app must survive: %v", err)
	}
}

func TestApprovalTarget_HeldReplayRefusedForRecreatedApp(t *testing.T) {
	rt, db, _ := riskyWebRouter(t)
	ctx := context.Background()
	env, err := db.GetEnvironment(ctx, "env_prod")
	if err != nil {
		t.Fatal(err)
	}
	id, err := rt.HoldForApproval(ctx, env, "web", "levelrail/web:2", store.DeployAttemptSourceCompose,
		deploy.HeldRequest{Kind: deploy.HeldKindCompose}, SystemApprovalActor)
	if err != nil {
		t.Fatal(err)
	}
	a, err := db.GetDeployApproval(ctx, id)
	if err != nil || a.HeldState == "" {
		t.Fatalf("hold must record its target: %+v, %v", a, err)
	}
	if err := rt.checkApprovalTarget(ctx, a); err != nil {
		t.Fatalf("unchanged app refused: %v", err)
	}
	if err := db.DeleteDesiredService(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "levelrail/other:1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := rt.checkApprovalTarget(ctx, a); err == nil {
		t.Fatal("recreated app accepted")
	}
}

func requestHeldRemoval(t *testing.T, rt *Router, c *http.Cookie, method, path, body string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, c, method, path, body))
	var res deployTriggerResult
	if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &res) != nil || res.PendingApproval == nil {
		t.Fatalf("%s %s = %d %s, want it held", method, path, rec.Code, rec.Body.String())
	}
	return res.PendingApproval.ID
}

func approveAsSecondPerson(t *testing.T, rt *Router, db *store.DB, id string) *httptest.ResponseRecorder {
	t.Helper()
	approver := storeUserWithAbilitiesForTest(t, db, "approver@example.com", []string{AbilityRead, AbilityDeploy})
	cookie := sessionCookieForTest(t, rt, approver.ID)
	grantApprovalStepUp(t, rt, cookie, "web")
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/deploy-approvals/"+id+"/approve", ""))
	return rec
}

const (
	webAppPath     = "/api/v1/apps/web"
	webRestorePath = "/api/v1/recently-deleted/app/web/restore"
)

func TestRiskyApprovals_DeleteRefusedAfterUndo(t *testing.T) {
	rt, db, _, requester := newSecretsRestoreRouter(t)
	seedSecondApprovalFixture(t, rt, db)
	ctx := context.Background()
	id := requestHeldRemoval(t, rt, requester, http.MethodDelete, webAppPath, "")
	filed, err := db.GetDeployApproval(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	// With the gate off the app is deleted and undone while the first request still waits.
	enableRiskyProjects(t, rt, `[]`)
	if got := secretsDo(t, rt, requester, http.MethodDelete, webAppPath, ""); got != http.StatusNoContent {
		t.Fatalf("delete = %d", got)
	}
	if got := secretsDo(t, rt, requester, http.MethodPost, webRestorePath, `{"confirm":"web"}`); got != http.StatusOK {
		t.Fatalf("undo = %d", got)
	}
	enableRiskyProjects(t, rt, `["proj_1"]`)
	if err := rt.checkApprovalTarget(ctx, filed); err == nil {
		t.Fatal("the undone app matches a delete filed before the undo")
	}
	if rec := approveAsSecondPerson(t, rt, db, id); rec.Code != http.StatusConflict {
		t.Fatalf("approve = %d %s, want 409", rec.Code, rec.Body.String())
	}
	if _, err := db.GetDesiredService(ctx, "web"); err != nil {
		t.Fatalf("the undone app must survive: %v", err)
	}
}

// heldRestoreOfWeb deletes web with the gate off, then files a restore that waits.
func heldRestoreOfWeb(t *testing.T, rt *Router, requester *http.Cookie) string {
	t.Helper()
	enableRiskyProjects(t, rt, `[]`)
	if got := secretsDo(t, rt, requester, http.MethodDelete, webAppPath, ""); got != http.StatusNoContent {
		t.Fatalf("delete = %d", got)
	}
	enableRiskyProjects(t, rt, `["proj_1"]`)
	return requestHeldRemoval(t, rt, requester, http.MethodPost, webRestorePath, `{"confirm":"web"}`)
}

func TestRiskyApprovals_RestoreRefusedForNewerDeletion(t *testing.T) {
	rt, db, _, requester := newSecretsRestoreRouter(t)
	seedSecondApprovalFixture(t, rt, db)
	ctx := context.Background()
	id := heldRestoreOfWeb(t, rt, requester)
	e, err := rt.liveDeleted(ctx, store.RecentlyDeletedApp, "web")
	if err != nil {
		t.Fatal(err)
	}
	e.DeletedAt = e.DeletedAt.Add(time.Second)
	if err := db.AddRecentlyDeleted(ctx, e); err != nil {
		t.Fatal(err)
	}
	if rec := approveAsSecondPerson(t, rt, db, id); rec.Code != http.StatusConflict {
		t.Fatalf("approve = %d %s, want 409", rec.Code, rec.Body.String())
	}
	if _, err := db.GetDesiredService(ctx, "web"); err == nil {
		t.Fatal("the newer deletion was undone by an older approval")
	}
}

func TestRiskyApprovals_RestoreRefusedWhenVolumeIsGone(t *testing.T) {
	rt, db, _, requester := newSecretsRestoreRouter(t)
	seedSecondApprovalFixture(t, rt, db)
	ctx := context.Background()
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	svc.Volumes = []store.ServiceVolume{{Name: "web-data", ContainerPath: "/data"}}
	if err := db.SaveDesiredService(ctx, *svc); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, "web", "env_prod"); err != nil {
		t.Fatal(err)
	}
	id := heldRestoreOfWeb(t, rt, requester)
	rt.execRuntime = func(string) (docker.Runtime, error) { return bareRuntime{}, nil }
	rt.backupProtection = &fakeBackupProtection{known: true}
	if rec := approveAsSecondPerson(t, rt, db, id); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "web-data") {
		t.Fatalf("approve = %d %s, want 409 naming the volume", rec.Code, rec.Body.String())
	}
	if _, err := db.GetDesiredService(ctx, "web"); err == nil {
		t.Fatal("the app came back without its volume")
	}
}

func TestRiskyApprovals_RepeatedDeleteFilesOneRequest(t *testing.T) {
	rt, db := newTestRouter(t)
	requester := loginTestSession(t, rt, db)
	seedSecondApprovalFixture(t, rt, db)
	first := requestHeldRemoval(t, rt, requester, http.MethodDelete, webAppPath, "")
	if again := requestHeldRemoval(t, rt, requester, http.MethodDelete, webAppPath, ""); again != first {
		t.Fatalf("retry filed %s, want the open request %s", again, first)
	}
	if got := len(pendingApprovals(t, db, store.DeployApprovalActionDeleteApp)); got != 1 {
		t.Fatalf("pending deletes = %d, want 1", got)
	}
	// Someone else's request for the same app ends with the delete that answers it.
	other := storeUserWithAbilitiesForTest(t, db, "other@example.com", []string{AbilityRead, AbilityWrite, AbilityDeploy})
	requestHeldRemoval(t, rt, sessionCookieForTest(t, rt, other.ID), http.MethodDelete, webAppPath, "")
	if rec := approveAsSecondPerson(t, rt, db, first); rec.Code != http.StatusOK {
		t.Fatalf("approve = %d %s", rec.Code, rec.Body.String())
	}
	if got := len(pendingApprovals(t, db, store.DeployApprovalActionDeleteApp)); got != 0 {
		t.Fatalf("pending deletes after the delete = %d, want 0", got)
	}
}

func TestCheckApprovalTarget_RefusesRemovalWithoutTarget(t *testing.T) {
	rt, db := newTestRouter(t)
	seedProtectedDeployFixture(t, db)
	for _, action := range []string{store.DeployApprovalActionDeleteApp, store.DeployApprovalActionRestoreApp} {
		if err := rt.checkApprovalTarget(context.Background(), store.DeployApproval{ServiceName: "web", Action: action}); err == nil {
			t.Errorf("%s without a recorded target was accepted", action)
		}
	}
}

func TestRiskyApprovals_DeleteRefusedWhenRequesterLostWrite(t *testing.T) {
	cases := map[string]func(ctx context.Context, db *store.DB, userID string) error{
		"write removed": func(ctx context.Context, db *store.DB, userID string) error {
			return db.UpdateUserAbilities(ctx, userID, []string{AbilityRead, AbilityDeploy})
		},
		"user deleted": func(ctx context.Context, db *store.DB, userID string) error { return db.DeleteUser(ctx, userID) },
	}
	for name, revoke := range cases {
		t.Run(name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			loginTestSession(t, rt, db)
			seedSecondApprovalFixture(t, rt, db)
			ctx := context.Background()
			u := storeUserWithAbilitiesForTest(t, db, "requester@example.com", []string{AbilityRead, AbilityWrite, AbilityDeploy})
			id := requestHeldRemoval(t, rt, sessionCookieForTest(t, rt, u.ID), http.MethodDelete, webAppPath, "")
			if err := revoke(ctx, db, u.ID); err != nil {
				t.Fatal(err)
			}
			if rec := approveAsSecondPerson(t, rt, db, id); rec.Code != http.StatusConflict {
				t.Fatalf("approve = %d %s, want 409", rec.Code, rec.Body.String())
			}
			if _, err := db.GetDesiredService(ctx, "web"); err != nil {
				t.Fatalf("the app must survive: %v", err)
			}
			if got := len(pendingApprovals(t, db, store.DeployApprovalActionDeleteApp)); got != 0 {
				t.Fatalf("pending deletes = %d, want the request closed", got)
			}
		})
	}
}

func TestApprovedDelete_ChecksTargetBeforeDetaching(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	seedProtectedDeployFixture(t, db)
	// A missing cluster counts as already removed, so a late check would have dropped this target.
	if err := db.SetAppK8sTarget(ctx, store.AppK8sTarget{App: "web", Cluster: "gone", Namespace: "default"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := db.InsertAppLANOpen(ctx, store.AppLANOpen{
		AppName: "web", OpenedAt: now.Format(time.RFC3339), ExpiresAt: now.Add(time.Hour).Format(time.RFC3339), BindAddress: "0.0.0.0", HostPort: 18080,
	}); err != nil {
		t.Fatal(err)
	}
	stale := store.DeployApproval{ServiceName: "web", Action: store.DeployApprovalActionDeleteApp, HeldState: "an earlier app"}
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/apps/web", nil)
	req.SetPathValue("name", "web")
	rec := httptest.NewRecorder()
	rt.handleDeleteApp(rec, req.WithContext(context.WithValue(ctx, riskyApprovedKey{}, stale)))
	if rec.Code != http.StatusConflict {
		t.Fatalf("stale delete = %d %s, want 409", rec.Code, rec.Body.String())
	}
	if _, err := db.GetAppK8sTarget(ctx, "web"); err != nil {
		t.Errorf("cluster target dropped by a refused delete: %v", err)
	}
	if open, err := db.GetAppLANOpen(ctx, "web"); err != nil || open == nil {
		t.Errorf("network opening closed by a refused delete: %v, %v", open, err)
	}
	if _, err := db.GetDesiredService(ctx, "web"); err != nil {
		t.Errorf("app gone after a refused delete: %v", err)
	}
}

func TestApprovedDelete_StackTokenFollowsDeleteRoute(t *testing.T) {
	rt, db, cookie, _, id := stackTokenFixture(t, applyVerbs, []string{AbilityRead, AbilityWrite})
	ctx := t.Context()
	_, planOnly := mintStackToken(t, rt, cookie, "shop-prod", []string{store.StackVerbPlan}, []string{AbilityRead})
	for _, name := range []string{"web", "blogapp", "loose"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "img:v1", Port: 80}); err != nil {
			t.Fatal(err)
		}
		if err := db.UpdateServiceProject(ctx, name, "p-shop"); err != nil {
			t.Fatal(err)
		}
	}
	shop, err := db.GetStackByName(ctx, "shop-prod")
	if err != nil {
		t.Fatal(err)
	}
	blog, err := db.GetStackByName(ctx, "blog-prod")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []store.StackLedgerEntry{
		{StackID: shop.ID, Kind: "App", Key: "App/web"},
		{StackID: blog.ID, Kind: "App", Key: "App/blogapp"},
	} {
		if err := db.UpsertStackResource(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	check := func(label, app, tokenID string, want bool) {
		t.Helper()
		got, err := rt.requesterMayStillRemoveOrRestore(ctx, store.DeployApproval{
			ServiceName: app, Action: store.DeployApprovalActionDeleteApp, RequestedByType: store.PrincipalTypeToken, RequestedBy: tokenID,
		})
		if err != nil || got != want {
			t.Errorf("%s: allowed = %v, %v, want %v", label, got, err, want)
		}
	}
	if err := db.UpdateStackSettings(ctx, shop.ID, false, shop.DriftPolicy, false); err != nil {
		t.Fatal(err)
	}
	check("prune not allowed", "web", id, false)
	if err := db.UpdateStackSettings(ctx, shop.ID, true, shop.DriftPolicy, false); err != nil {
		t.Fatal(err)
	}
	check("owned app", "web", id, true)
	check("app of another stack", "blogapp", id, false)
	check("app no stack owns", "loose", id, false)
	check("plan only token", "web", planOnly, false)

	// Every other stored action has no route a stack token may use.
	for _, pattern := range []string{deployRoutePattern, restoreRoutePattern} {
		if _, _, ok, err := rt.principalAbilities(withAgentRoute(ctx, pattern), store.AppAutoPromote{
			AppName: "web", TargetApp: "web", EnabledByType: store.PrincipalTypeToken, EnabledByID: id,
		}, true); err != nil || ok {
			t.Errorf("%s: ok = %v, %v, want refused", pattern, ok, err)
		}
	}
}

func TestApprovedDelete_AgentPassesDeleteGate(t *testing.T) {
	rt, db, _, token := heldDeploySetup(t)
	ctx := context.Background()
	rec, err := rt.lookupBearerToken(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	check := func(label, pattern string, want bool) {
		t.Helper()
		if got, err := rt.agentMayPromote(withAgentRoute(ctx, pattern), rec, "devapp"); err != nil || got != want {
			t.Errorf("%s: allowed = %v, %v, want %v", label, got, err, want)
		}
	}
	check("delete without a pass", deleteRoutePattern, true)
	// A task pass covers deploys but never an app delete.
	if err := db.SetAgentPassApps(ctx, rec.AgentID, []string{"devapp"}); err != nil {
		t.Fatal(err)
	}
	check("deploy with a pass", deployRoutePattern, true)
	check("delete with a pass", deleteRoutePattern, false)
}

func TestRiskyApprovals_ConcurrentDeletesFileOneRequest(t *testing.T) {
	rt, db := newTestRouter(t)
	requester := loginTestSession(t, rt, db)
	seedSecondApprovalFixture(t, rt, db)
	const callers = 8
	reqs := make([]*http.Request, callers)
	for i := range reqs {
		reqs[i] = authedRequest(t, requester, http.MethodDelete, webAppPath, "")
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	for _, req := range reqs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if rec := serve(rt, req); rec.Code != http.StatusAccepted {
				t.Errorf("delete = %d %s, want 202", rec.Code, rec.Body.String())
			}
		}()
	}
	close(start)
	wg.Wait()
	if got := len(pendingApprovals(t, db, store.DeployApprovalActionDeleteApp)); got != 1 {
		t.Fatalf("pending deletes = %d, want 1", got)
	}
}
