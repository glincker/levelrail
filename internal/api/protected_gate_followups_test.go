package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

// TestImportBundleReplaceProtected checks a replacing import cannot redeploy
// an app in a protected environment.
func TestImportBundleReplaceProtected(t *testing.T) {
	t.Parallel()
	for _, protected := range []bool{true, false} {
		rt, db, cookie := newProtectedGateRouter(t, protected)
		rec := httptest.NewRecorder()
		path := "/api/v1/apps/import-bundle?name=web&replace=true&confirm=web"
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, path, bundleBody(t)))
		refused := rec.Code == http.StatusConflict && strings.Contains(rec.Body.String(), protectedGateMsg)
		if refused != protected {
			t.Errorf("protected=%v: status = %d body = %s", protected, rec.Code, rec.Body.String())
		}
		if protected {
			if _, err := db.GetDesiredService(context.Background(), "web-web"); err == nil {
				t.Errorf("refused import still saved a service")
			}
		}
	}
}

// TestBulkMoveToProjectProtected checks a bulk project move, which clears the
// environment, skips an app in a protected environment.
func TestBulkMoveToProjectProtected(t *testing.T) {
	t.Parallel()
	for _, protected := range []bool{true, false} {
		rt, db, cookie := newProtectedGateRouter(t, protected)
		if err := db.SaveProject(context.Background(), store.Project{ID: "proj_2", Name: "other", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		body := `{"action":"move-to-project","names":["web"],"value":"proj_2"}`
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/bulk", body))
		var resp bulkAppsResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || len(resp.Results) != 1 {
			t.Fatalf("protected=%v: status %d decode %v: %s", protected, rec.Code, err, rec.Body.String())
		}
		want := bulkStatusOK
		if protected {
			want = bulkStatusSkipped
		}
		if got := resp.Results[0].Status; got != want {
			t.Errorf("protected=%v: status = %q (%s), want %q", protected, got, resp.Results[0].Message, want)
		}
		svc, err := db.GetDesiredService(context.Background(), "web")
		if err != nil {
			t.Fatal(err)
		}
		if protected && (svc.EnvironmentID != "env_prod" || svc.ProjectID == "proj_2") {
			t.Errorf("protected app moved: env %q project %q", svc.EnvironmentID, svc.ProjectID)
		}
	}
}

// webAsStack turns the plain app of newProtectedGateRouter into a stack with one member in the same environment.
func webAsStack(t *testing.T, db *store.DB) {
	t.Helper()
	ctx := context.Background()
	if err := db.DeleteDesiredService(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveApp(ctx, store.App{ID: "web", Name: "web", CreatedAt: "2026-08-20T00:00:00Z", UpdatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web-old", AppID: "web", Image: "levelrail/web:1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, "web-old", "env_prod"); err != nil {
		t.Fatal(err)
	}
}

// TestComposeDeployProtectedHeld checks a compose deploy into a protected
// environment becomes a pending approval instead of a write or a dead end.
func TestComposeDeployProtectedHeld(t *testing.T) {
	t.Parallel()
	compose := "services:\n  api:\n    image: levelrail/api:2\n"
	for _, protected := range []bool{true, false} {
		rt, db, cookie := newProtectedGateRouter(t, protected)
		webAsStack(t, db)
		rt.deploySafety = db
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/compose", compose))
		held := rec.Code == http.StatusAccepted && strings.Contains(rec.Body.String(), "awaits approval")
		if held != protected {
			t.Errorf("protected=%v: status = %d body = %s", protected, rec.Code, rec.Body.String())
		}
		if !protected {
			continue
		}
		if _, err := db.GetDesiredService(context.Background(), "web-api"); err == nil {
			t.Errorf("held compose deploy saved a service before approval")
		}
		approvals, err := db.ListDeployApprovals(context.Background(), "", "web")
		if err != nil || len(approvals) != 1 || approvals[0].Action != store.DeployApprovalActionReplay {
			t.Fatalf("approvals = %+v, %v; want one pending replay", approvals, err)
		}
		var body heldActionResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || !body.Held || body.Status != "held" || body.ApprovalID != approvals[0].ID {
			t.Errorf("held body = %+v, %v; want approval %s", body, err, approvals[0].ID)
		}
		// The approved replay deploys exactly the held file.
		req, ok := rt.heldRequestOf(context.Background(), approvals[0].HeldAttemptID)
		if !ok || req.Kind != deploy.HeldKindCompose {
			t.Fatalf("held request = %+v, %v", req, ok)
		}
		if err := rt.ReleaseHandlers()[req.Kind](context.Background(), store.DeployAttempt{ID: approvals[0].HeldAttemptID, ServiceName: "web"}, req); err != nil {
			t.Fatalf("replay: %v", err)
		}
		if svc, err := db.GetDesiredService(context.Background(), "web-api"); err != nil || svc.Image != "levelrail/api:2" {
			t.Errorf("replayed service = %+v, %v", svc, err)
		}
	}
}

// TestHeldComposeVariablesSealedAndDropped checks held ${VAR} values are stored encrypted, survive a restart
// requeue for the replay, and are gone once the attempt is final.
func TestHeldComposeVariablesSealedAndDropped(t *testing.T) {
	t.Parallel()
	const value = "held-variable-value"
	ctx := context.Background()
	rt, db, cookie := newProtectedGateRouter(t, true)
	webAsStack(t, db)
	rt.deploySafety = db
	payload, _ := json.Marshal(map[string]any{
		"compose_yaml": "services:\n  api:\n    image: levelrail/api:2\n    environment:\n      TOKEN: \"${TOKEN:?set it}\"\n",
		"variables":    map[string]string{"TOKEN": value},
	})
	send := func() int {
		req := authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/compose", string(payload))
		req.Header.Set("Content-Type", "application/json")
		return serve(rt, req).Code
	}
	rt.secrets = nil
	if code := send(); code != http.StatusServiceUnavailable {
		t.Fatalf("hold without a master key = %d, want refused", code)
	}
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	rt.secrets = secrets.NewManager(db, mk)
	if code := send(); code != http.StatusAccepted {
		t.Fatalf("hold = %d, want accepted", code)
	}
	approvals, err := db.ListDeployApprovals(ctx, "", "web")
	if err != nil || len(approvals) != 1 {
		t.Fatalf("approvals = %+v, %v", approvals, err)
	}
	id := approvals[0].HeldAttemptID
	from := store.DeployAttemptStatusAwaitingApproval
	move := func(to string) deploy.HeldRequest {
		t.Helper()
		if ok, err := db.TransitionDeployAttempt(ctx, id, from, to, ""); err != nil || !ok {
			t.Fatalf("move %s to %s = %v, %v", from, to, ok, err)
		}
		from = to
		a, err := db.GetDeployAttempt(ctx, id)
		if err != nil || strings.Contains(a.HeldRequest, value) {
			t.Fatalf("%s row holds the plain value or failed to load: %v", to, err)
		}
		req, _ := rt.heldRequestOf(ctx, id)
		return req
	}
	move(store.DeployAttemptStatusRunning)
	move(store.DeployAttemptStatusHeld)
	req := move(store.DeployAttemptStatusRunning)
	if err := rt.ReleaseHandlers()[req.Kind](ctx, store.DeployAttempt{ID: id, ServiceName: "web"}, req); err != nil {
		t.Fatalf("replay: %v", err)
	}
	if svc, err := db.GetDesiredService(ctx, "web-api"); err != nil || svc.Env["TOKEN"] != value {
		t.Fatalf("replayed service = %+v, %v", svc, err)
	}
	if req := move(store.DeployAttemptStatusSucceeded); len(req.ComposeVariablesSealed) != 0 || req.Compose == "" {
		t.Fatalf("finished request = %+v, want only the variables gone", req)
	}
}

// TestFreezeReleaseGitDeployNeedsApproval checks a git deploy held by a freeze
// waits for approval when its app is protected, and an approved replay deploys once.
func TestFreezeReleaseGitDeployNeedsApproval(t *testing.T) {
	t.Parallel()
	req := deploy.HeldRequest{Kind: deploy.HeldKindGit, CheckoutRef: "abc", CommitLabel: "abc", CommitSHA: "abc", Origin: store.DeployAttemptSourceWebhook}
	for _, protected := range []bool{true, false} {
		rt, db, _ := newProtectedGateRouter(t, protected)
		rt.deploySafety = db
		ctx := context.Background()
		handler := rt.ReleaseHandlers()[deploy.HeldKindGit]
		held := store.DeployAttempt{ID: "att_1", ServiceName: "web", Image: "web:abc", Source: store.DeployAttemptSourceWebhook, Status: store.DeployAttemptStatusHeld}
		err := handler(ctx, held, req)
		approvals, lerr := db.ListDeployApprovals(ctx, "", "web")
		if lerr != nil {
			t.Fatal(lerr)
		}
		if protected {
			// Replay would fail on the missing git source, so a parked sentinel means it was held instead.
			var parked *deploy.ParkedError
			if !errors.As(err, &parked) || len(approvals) != 1 || parked.ApprovalID != approvals[0].ID {
				t.Fatalf("freeze release: err %v, approvals %d; want parked", err, len(approvals))
			}
			stored, ok := rt.heldRequestOf(ctx, approvals[0].HeldAttemptID)
			if !ok || stored.CommitSHA != "abc" {
				t.Fatalf("parked request = %+v, %v", stored, ok)
			}
		} else if err == nil || !strings.Contains(err.Error(), "load git source") || len(approvals) != 0 {
			t.Fatalf("unprotected release: err %v, approvals %d; want a deploy attempt", err, len(approvals))
		}
		// An approved replay reaches the deploy and never holds again.
		before := len(approvals)
		approved := store.DeployAttempt{ID: "att_2", ServiceName: "web", Image: "web:abc", Status: store.DeployAttemptStatusAwaitingApproval}
		if err := handler(ctx, approved, req); err == nil || !strings.Contains(err.Error(), "load git source") {
			t.Fatalf("approved replay err = %v, want a deploy attempt", err)
		}
		if after, _ := db.ListDeployApprovals(ctx, "", "web"); len(after) != before {
			t.Fatalf("approved replay created %d new approvals", len(after)-before)
		}
	}
}

type noFreezeWindows struct{}

func (noFreezeWindows) ListDeployFreezeWindows(context.Context, ...string) ([]store.DeployFreezeWindow, error) {
	return nil, nil
}

func freezeReleaser(rt *Router, db *store.DB) deploy.Releaser {
	return deploy.Releaser{Store: db, Freeze: noFreezeWindows{}, Now: time.Now, Logger: slog.Default(), Handlers: rt.ReleaseHandlers()}
}

func freezeHeldGitRouter(t *testing.T) (*Router, *store.DB, *http.Cookie) {
	t.Helper()
	rt, db, requester, _ := newProtectedSafetyRouter(t, nil)
	seedGitSourceForSchedule(t, db)
	rt.gitSourceSecrets = newFakeGitSourceSecrets()
	rt.resolveBranchSHA = func(context.Context, string, string, string) (string, error) { return strings.Repeat("e", 40), nil }
	if put := serve(rt, authedRequest(t, requester, http.MethodPut, "/api/v1/apps/web/deploy-freeze", alwaysFrozen())); put.Code != http.StatusOK {
		t.Fatalf("freeze put = %d %s", put.Code, put.Body.String())
	}
	return rt, db, requester
}

// A person-started deploy held by a freeze keeps its requester through the release, so they cannot approve it.
func TestFreezeReleaseKeepsRequesterForApproval(t *testing.T) {
	rt, db, _ := freezeHeldGitRouter(t)
	ctx := withGitDeployActor(context.Background(), ApprovalActor{Type: store.PrincipalTypeUser, ID: "u-freeze", Name: "Freeze"})
	if msg, err := rt.triggerGitDeploy(ctx, "web", "main", store.DeployAttemptSourceManual); err != nil || !strings.HasPrefix(msg, "held:") {
		t.Fatalf("triggerGitDeploy() = %q, %v; want held by the freeze", msg, err)
	}
	if n, err := freezeReleaser(rt, db).ReleaseDue(context.Background()); err != nil || n != 1 {
		t.Fatalf("ReleaseDue() = %d, %v", n, err)
	}
	pending, err := db.ListDeployApprovals(context.Background(), store.DeployApprovalStatusPending, "web")
	if err != nil || len(pending) != 1 {
		t.Fatalf("approvals = %+v, %v; want one pending", pending, err)
	}
	if a := pending[0]; a.RequestedByType != store.PrincipalTypeUser || a.RequestedBy != "u-freeze" {
		t.Fatalf("requester = %s/%s, want the original user", a.RequestedByType, a.RequestedBy)
	}
	if _, err := rt.loadDecidableApprovalAs(context.Background(), pending[0].ID, store.PrincipalTypeUser, "u-freeze"); !errors.Is(err, errSameApprover) {
		t.Fatalf("self approval error = %v, want errSameApprover", err)
	}
	// The original held attempt ends as superseded, not succeeded.
	var orig *store.DeployAttempt
	for _, a := range heldAttempts(t, db) {
		if a.Source == store.DeployAttemptSourceManual {
			orig = &a
		}
	}
	if orig == nil || orig.Status != store.DeployAttemptStatusSuperseded || !strings.Contains(orig.Reason, "awaiting approval "+pending[0].ID) {
		t.Fatalf("original attempt = %+v", orig)
	}
}

// A schedule-origin hold has no person, so its release files under the system.
func TestFreezeReleaseScheduleFilesUnderSystem(t *testing.T) {
	rt, db, _ := freezeHeldGitRouter(t)
	if msg, err := rt.TriggerScheduledDeploy(context.Background(), "web", "main"); err != nil || !strings.HasPrefix(msg, "held:") {
		t.Fatalf("TriggerScheduledDeploy() = %q, %v", msg, err)
	}
	if n, err := freezeReleaser(rt, db).ReleaseDue(context.Background()); err != nil || n != 1 {
		t.Fatalf("ReleaseDue() = %d, %v", n, err)
	}
	pending, err := db.ListDeployApprovals(context.Background(), store.DeployApprovalStatusPending, "web")
	if err != nil || len(pending) != 1 || pending[0].RequestedBy != SystemApprovalActor.ID {
		t.Fatalf("approvals = %+v, %v; want one under system", pending, err)
	}
}

// A legacy held row with no recorded origin is refused (terminally) on a protected app, whatever its source says.
func TestFreezeReleaseUnknownRequesterFailsClosed(t *testing.T) {
	rt, db, _, _ := newProtectedSafetyRouter(t, nil)
	handler := rt.ReleaseHandlers()[deploy.HeldKindGit]
	a := store.DeployAttempt{ID: "att_legacy", ServiceName: "web", Source: store.DeployAttemptSourceWebhook, Status: store.DeployAttemptStatusHeld, StartedAt: time.Now()}
	err := handler(context.Background(), a, deploy.HeldRequest{Kind: deploy.HeldKindGit, CommitSHA: "abc"})
	if err == nil || errors.Is(err, deploy.ErrDeferred) || !strings.Contains(err.Error(), "held before upgrade") {
		t.Fatalf("err = %v, want a refusal", err)
	}
	if got, _ := db.ListDeployApprovals(context.Background(), "", "web"); len(got) != 0 {
		t.Fatalf("approvals = %+v, want none", got)
	}
}

// Releasing an older freeze-held push must not expire a newer pending approval.
func TestFreezeReleaseOlderKeepsNewerApproval(t *testing.T) {
	rt, db, _, _ := newProtectedSafetyRouter(t, nil)
	older := store.DeployAttempt{ID: "att_old", ServiceName: "web", Source: store.DeployAttemptSourceWebhook, Status: store.DeployAttemptStatusHeld, StartedAt: time.Now().Add(-time.Hour)}
	env, _, err := rt.protectedEnvironmentOf(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	newerID, err := rt.HoldForApproval(context.Background(), env, "web", "web:new", store.DeployAttemptSourceWebhook, deploy.HeldRequest{Kind: deploy.HeldKindGit, CommitSHA: "new"}, SystemApprovalActor)
	if err != nil {
		t.Fatal(err)
	}
	err = rt.ReleaseHandlers()[deploy.HeldKindGit](context.Background(), older, deploy.HeldRequest{Kind: deploy.HeldKindGit, CommitSHA: "old", Origin: store.DeployAttemptSourceWebhook})
	if !errors.Is(err, deploy.ErrReleaseSuperseded) {
		t.Fatalf("err = %v, want ErrReleaseSuperseded", err)
	}
	pending, _ := db.ListDeployApprovals(context.Background(), store.DeployApprovalStatusPending, "web")
	if len(pending) != 1 || pending[0].ID != newerID {
		t.Fatalf("pending = %+v, want only the newer approval", pending)
	}
}

// A stale automatic deploy still finishes superseded, not failed.
func TestFinishSupersededRecognisesStaleDeploy(t *testing.T) {
	rt, db, _, _ := newProtectedSafetyRouter(t, nil)
	ctx := context.Background()
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "att_stale", ServiceName: "web", Source: store.DeployAttemptSourceWebhook, Status: store.DeployAttemptStatusRunning, StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if !rt.finishSuperseded(ctx, "att_stale", &deploy.SupersededError{Message: "a newer deploy already ran"}) {
		t.Fatal("stale deploy was not treated as superseded")
	}
	if got, err := db.GetDeployAttempt(ctx, "att_stale"); err != nil || got.Status != store.DeployAttemptStatusSuperseded {
		t.Fatalf("attempt = %+v, %v", got, err)
	}
}

// Parking an older release leaves approvals filed after its start decidable.
func TestSupersedeHeldDeploysBeforeKeepsNewer(t *testing.T) {
	rt, db, _, _ := newProtectedSafetyRouter(t, nil)
	ctx := context.Background()
	env, _, err := rt.protectedEnvironmentOf(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	id, err := rt.HoldForApproval(ctx, env, "web", "web:n", store.DeployAttemptSourceWebhook, deploy.HeldRequest{Kind: deploy.HeldKindGit, CommitSHA: "n"}, SystemApprovalActor)
	if err != nil {
		t.Fatal(err)
	}
	rt.supersedeHeldDeploysBefore(ctx, "web", time.Now().Add(-time.Hour))
	if p, _ := db.ListDeployApprovals(ctx, store.DeployApprovalStatusPending, "web"); len(p) != 1 || p[0].ID != id {
		t.Fatalf("pending = %+v, want the newer approval kept", p)
	}
	rt.supersedeHeldDeploys(ctx, "web")
	if p, _ := db.ListDeployApprovals(ctx, store.DeployApprovalStatusPending, "web"); len(p) != 0 {
		t.Fatalf("pending = %+v, want none after a plain supersede", p)
	}
}

// The real push, poll and lost-image hold paths record a system origin, so their freeze release gets an approval.
func TestFreezeReleaseAutomaticPathsFileUnderSystem(t *testing.T) {
	sha := strings.Repeat("f", 40)
	paths := map[string]func(rt *Router){
		"push webhook": func(rt *Router) {
			if s, _, _ := rt.admitGitPush(context.Background(), "web", webhook.PushEvent{After: sha, Ref: "refs/heads/main"}); s != http.StatusAccepted {
				t.Fatalf("admitGitPush status = %d", s)
			}
		},
		"lost image rebuild": func(rt *Router) {
			cur := store.DeployCursor{}
			rt.enqueueLostImageRebuild(context.Background(), store.DesiredService{Name: "web"}, store.DeployAttempt{ID: "att_b", CommitSHA: sha, Image: "web:f", Source: store.DeployAttemptSourceManual}, cur, "fffffff")
		},
	}
	for name, run := range paths {
		t.Run(name, func(t *testing.T) {
			rt, db, _ := freezeHeldGitRouter(t)
			run(rt)
			if n, err := freezeReleaser(rt, db).ReleaseDue(context.Background()); err != nil || n != 1 {
				t.Fatalf("ReleaseDue() = %d, %v", n, err)
			}
			pending, err := db.ListDeployApprovals(context.Background(), store.DeployApprovalStatusPending, "web")
			if err != nil || len(pending) != 1 || pending[0].RequestedBy != SystemApprovalActor.ID {
				t.Fatalf("approvals = %+v, %v; want one under system", pending, err)
			}
		})
	}
}

// A PR comment deploy held by a freeze files under the commenter on release.
func TestFreezeReleasePRCommentFilesUnderCommenter(t *testing.T) {
	rt, db, _ := freezeHeldGitRouter(t)
	ctx := withGitDeployActor(context.Background(), ApprovalActor{Type: "pr_comment", ID: "octo", Name: "octo"})
	if msg, err := rt.triggerGitDeploy(ctx, "web", "main", store.DeployAttemptSourcePRComment); err != nil || !strings.HasPrefix(msg, "held:") {
		t.Fatalf("triggerGitDeploy() = %q, %v", msg, err)
	}
	if n, err := freezeReleaser(rt, db).ReleaseDue(context.Background()); err != nil || n != 1 {
		t.Fatalf("ReleaseDue() = %d, %v", n, err)
	}
	pending, err := db.ListDeployApprovals(context.Background(), store.DeployApprovalStatusPending, "web")
	if err != nil || len(pending) != 1 || pending[0].RequestedBy != "octo" || pending[0].RequestedByType != "pr_comment" {
		t.Fatalf("approvals = %+v, %v; want one under the commenter", pending, err)
	}
}

// The tag, poll and gated branch hold paths record a system origin, so their freeze release files under system.
func TestFreezeReleaseTagPollGatedFileUnderSystem(t *testing.T) {
	sha := strings.Repeat("a", 40)
	gs := store.GitSource{ServiceName: "web", RepoURL: "https://example.com/org/web.git", Branch: "main", BuildType: "dockerfile"}
	paths := map[string]func(rt *Router, db *store.DB){
		"tag push": func(rt *Router, _ *store.DB) {
			stubReleaseTag(t, func() (string, error) { return sha, nil })
			if s, _ := rt.deployReleaseTag(context.Background(), "web", gs, "v1.0.0", ""); s != http.StatusAccepted {
				t.Fatalf("deployReleaseTag status = %d", s)
			}
		},
		"poller": func(rt *Router, db *store.DB) {
			rt.gitRel = db
			if err := rt.enqueuePolledHead(context.Background(), "web", gs, sha, ""); err != nil {
				t.Fatalf("enqueuePolledHead() = %v", err)
			}
		},
		"gated branch": func(rt *Router, _ *store.DB) {
			if s, _ := rt.startGatedBranchDeploy(context.Background(), "web", gs, sha, store.DeployAttemptSourceSchedule); s != http.StatusAccepted {
				t.Fatalf("startGatedBranchDeploy status = %d", s)
			}
			rt.ciGates().wg.Wait()
		},
	}
	for name, run := range paths {
		t.Run(name, func(t *testing.T) {
			rt, db, _ := freezeHeldGitRouter(t)
			run(rt, db)
			if n, err := freezeReleaser(rt, db).ReleaseDue(context.Background()); err != nil || n != 1 {
				t.Fatalf("ReleaseDue() = %d, %v", n, err)
			}
			pending, err := db.ListDeployApprovals(context.Background(), store.DeployApprovalStatusPending, "web")
			if err != nil || len(pending) != 1 || pending[0].RequestedBy != SystemApprovalActor.ID {
				t.Fatalf("approvals = %+v, %v; want one under system", pending, err)
			}
		})
	}
}

// A person-started deploy with no recorded actor cannot be filed on a protected app, so release refuses it.
func TestFreezeReleaseManualWithoutActorNeedsRequester(t *testing.T) {
	for _, source := range []string{store.DeployAttemptSourceManual, store.DeployAttemptSourcePRComment} {
		rt, db, _ := freezeHeldGitRouter(t)
		if msg, err := rt.triggerGitDeploy(context.Background(), "web", "main", source); err != nil || !strings.HasPrefix(msg, "held:") {
			t.Fatalf("%s triggerGitDeploy() = %q, %v", source, msg, err)
		}
		if _, err := freezeReleaser(rt, db).ReleaseDue(context.Background()); err != nil {
			t.Fatalf("%s ReleaseDue() = %v", source, err)
		}
		if pending, _ := db.ListDeployApprovals(context.Background(), "", "web"); len(pending) != 0 {
			t.Fatalf("%s approvals = %+v, want none", source, pending)
		}
		var reason string
		for _, a := range heldAttempts(t, db) {
			reason += a.Reason + "|"
		}
		if !strings.Contains(reason, "needs to know who started this deploy") {
			t.Fatalf("%s attempt reasons = %q, want the requester error", source, reason)
		}
	}
}

// A build hook freeze hold keeps the hook as requester on release, with the actor executeBuildHook stamps.
func TestFreezeReleaseBuildHookFilesUnderHook(t *testing.T) {
	rt, db, _ := freezeHeldGitRouter(t)
	actor := ApprovalActor{Type: "build_hook", ID: "bh_1", Name: "web/deploy"}
	if msg, err := rt.triggerGitDeploy(withGitDeployActor(context.Background(), actor), "web", "main", store.DeployAttemptSourceWebhook); err != nil || !strings.HasPrefix(msg, "held:") {
		t.Fatalf("triggerGitDeploy() = %q, %v", msg, err)
	}
	if n, err := freezeReleaser(rt, db).ReleaseDue(context.Background()); err != nil || n != 1 {
		t.Fatalf("ReleaseDue() = %d, %v", n, err)
	}
	pending, err := db.ListDeployApprovals(context.Background(), store.DeployApprovalStatusPending, "web")
	if err != nil || len(pending) != 1 || pending[0].RequestedBy != "bh_1" || pending[0].RequestedByType != "build_hook" {
		t.Fatalf("approvals = %+v, %v; want one under the build hook", pending, err)
	}
}

type lookupFailFreezeStore struct{ DeploySafetyStore }

func (lookupFailFreezeStore) ListDeployFreezeWindows(context.Context, ...string) ([]store.DeployFreezeWindow, error) {
	return nil, errors.New("freeze lookup down")
}

// An unreadable freeze never lets an unattended deploy run or be noted as seen.
func TestHoldIfFrozenRefusesWhenFreezeLookupFails(t *testing.T) {
	rt, db, _ := freezeHeldGitRouter(t)
	rt.deploySafety = lookupFailFreezeStore{rt.deploySafety}
	rt.gitRel = db
	held, msg := rt.holdIfFrozen(context.Background(), "web", deploy.HeldRequest{Kind: deploy.HeldKindGit}, "web:x", store.DeployAttemptSourceWebhook)
	if !held || !strings.HasPrefix(msg, "refused:") {
		t.Fatalf("holdIfFrozen() = %v, %q; want held and refused", held, msg)
	}
	gs := store.GitSource{ServiceName: "web", RepoURL: "https://example.com/org/web.git", Branch: "main", BuildType: "dockerfile"}
	if err := rt.enqueuePolledHead(context.Background(), "web", gs, strings.Repeat("b", 40), ""); err == nil {
		t.Fatal("enqueuePolledHead() = nil, want the refusal")
	}
	if rel, _ := db.GetGitSourceReliability(context.Background(), "web"); rel.LastSeenHead != "" {
		t.Fatalf("head noted as %q, want unseen", rel.LastSeenHead)
	}
	if _, err := rt.triggerGitDeploy(context.Background(), "web", "main", store.DeployAttemptSourceWebhook); err == nil {
		t.Fatal("triggerGitDeploy() = nil error, want refusal")
	}
}

// A refused push must be redelivered: the webhook answers 503 and the remembered head goes back.
func TestPushWebhookFreezeLookupFailureIs503AndRestoresHead(t *testing.T) {
	rt, db, _ := freezeHeldGitRouter(t)
	rt.gitRel = db
	ctx := context.Background()
	prev, next := strings.Repeat("1", 40), strings.Repeat("2", 40)
	if err := db.NoteGitSourceHead(ctx, "web", prev, time.Now(), true); err != nil {
		t.Fatal(err)
	}
	rt.deploySafety = lookupFailFreezeStore{rt.deploySafety}
	gs := store.GitSource{ServiceName: "web", RepoURL: "https://example.com/org/web.git", Branch: "main", BuildType: "dockerfile"}
	status, msg := rt.processGitPushWebhookPayload(ctx, "web", gs, []byte(`{"ref":"refs/heads/main","before":"`+prev+`","after":"`+next+`"}`), http.Header{})
	if status != http.StatusServiceUnavailable || !strings.HasPrefix(msg, "refused:") {
		t.Fatalf("push = %d %q, want 503 refused", status, msg)
	}
	if rel, _ := db.GetGitSourceReliability(ctx, "web"); rel.LastSeenHead != prev {
		t.Fatalf("head = %q, want rolled back to %q", rel.LastSeenHead, prev)
	}
	if s, _ := rt.deployReleaseTag(ctx, "web", gs, "v1.0.0", ""); s != http.StatusServiceUnavailable {
		t.Fatalf("tag push status = %d, want 503", s)
	}
}

// A gated deploy refused by an unreadable freeze leaves a visible failed attempt.
func TestGatedBranchFreezeLookupFailureRecordsAttempt(t *testing.T) {
	rt, db, _ := freezeHeldGitRouter(t)
	rt.deploySafety = lookupFailFreezeStore{rt.deploySafety}
	gs := store.GitSource{ServiceName: "web", RepoURL: "https://example.com/org/web.git", Branch: "main", BuildType: "dockerfile"}
	if s, _ := rt.startGatedBranchDeploy(context.Background(), "web", gs, strings.Repeat("a", 40), store.DeployAttemptSourceSchedule); s != http.StatusAccepted {
		t.Fatalf("status = %d", s)
	}
	rt.ciGates().wg.Wait()
	found := false
	for _, a := range heldAttempts(t, db) {
		found = found || (a.Status == store.DeployAttemptStatusFailed && strings.Contains(a.Error, "freeze could not be checked"))
	}
	if !found {
		t.Fatal("no failed attempt recorded for the refused gated deploy")
	}
}

// After CI passes, an unreadable freeze rolls the head back and leaves a failed attempt the poller can retry past.
// attemptAtRestoreStore records whether the failed attempt already existed when the head was put back.
type attemptAtRestoreStore struct {
	gitReliabilityStore
	db       *store.DB
	finished *bool
}

func (s attemptAtRestoreStore) NoteGitSourceHead(ctx context.Context, name, head string, at time.Time, webhook bool) error {
	if all, err := s.db.ListDeployAttempts(ctx, name); err == nil {
		for _, a := range all {
			if a.Status == store.DeployAttemptStatusFailed && strings.Contains(a.Error, "freeze could not be checked") {
				*s.finished = true
			}
		}
	}
	return s.gitReliabilityStore.NoteGitSourceHead(ctx, name, head, at, webhook)
}

func TestDeployGatedPushFreezeLookupFailureRollsBackHead(t *testing.T) {
	rt, db, _ := freezeHeldGitRouter(t)
	var finishedBeforeRestore bool
	rt.gitRel = attemptAtRestoreStore{gitReliabilityStore: db, db: db, finished: &finishedBeforeRestore}
	ctx := context.Background()
	prev, next := strings.Repeat("1", 40), strings.Repeat("2", 40)
	if err := db.NoteGitSourceHead(ctx, "web", next, time.Now(), true); err != nil {
		t.Fatal(err)
	}
	rt.deploySafety = lookupFailFreezeStore{rt.deploySafety}
	gs := store.GitSource{ServiceName: "web", RepoURL: "https://example.com/org/web.git", Branch: "main", BuildType: "dockerfile"}
	rt.deployGatedPush(ctx, "web", gs, webhook.PushEvent{Ref: "refs/heads/main", Before: prev, After: next}, prev)
	if rel, _ := db.GetGitSourceReliability(ctx, "web"); rel.LastSeenHead != prev {
		t.Fatalf("head = %q, want rolled back to %q", rel.LastSeenHead, prev)
	}
	if !finishedBeforeRestore {
		t.Fatal("head restored before the failed attempt was finished")
	}
	found := false
	for _, a := range heldAttempts(t, db) {
		found = found || (a.Status == store.DeployAttemptStatusFailed && strings.Contains(a.Error, "freeze could not be checked"))
	}
	if !found {
		t.Fatal("no failed attempt recorded")
	}
	if state, err := rt.commitDeployState(ctx, "web", next); err != nil || state != "" {
		t.Fatalf("commit state = %q, want none so the poll retries", state)
	}
}
