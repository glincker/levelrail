package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const queueWebV2 = `{"image":"levelrail/web:2","confirm":true,"queue_while_offline":true}`

// waitForNode queues a deploy of web:2 while worker-b is offline and returns the held attempt id.
func waitForNode(t *testing.T, rt *Router, cookie *http.Cookie) string {
	t.Helper()
	rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/deploys", queueWebV2))
	var res struct {
		DeployID       string            `json:"deploy_id"`
		WaitingForNode *nodeWaitResource `json:"waiting_for_node"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); rec.Code != http.StatusAccepted || err != nil {
		t.Fatalf("queue deploy = %d %s, %v", rec.Code, rec.Body.String(), err)
	}
	if res.WaitingForNode == nil || res.WaitingForNode.Node != "worker-b" || !res.WaitingForNode.ExpiresAt.After(time.Now()) || res.DeployID == "" {
		t.Fatalf("response = %s, want a wait for worker-b", rec.Body.String())
	}
	return res.DeployID
}

func releaseHeldDeploys(t *testing.T, rt *Router, db *store.DB) {
	t.Helper()
	r := deploy.Releaser{Store: db, Freeze: db, Handlers: rt.ReleaseHandlers(), Gate: rt.HeldDeployGate, Expired: rt.HeldDeployExpired, Own: rt.OwnRelease, Logger: discardLogger()}
	if _, err := r.ReleaseDue(context.Background()); err != nil {
		t.Fatalf("ReleaseDue: %v", err)
	}
}

func setWorkerOnline(t *testing.T, db *store.DB) {
	t.Helper()
	if err := db.UpdateNodeStatus(context.Background(), "node-b", store.NodeStatusOnline); err != nil {
		t.Fatal(err)
	}
}

func assertWait(t *testing.T, db *store.DB, id, status, reason, image string) {
	t.Helper()
	a, err := db.GetDeployAttempt(context.Background(), id)
	if err != nil || a.Status != status || !strings.Contains(a.Reason, reason) {
		t.Fatalf("attempt = %+v, %v; want %s with reason %q", a, err, status, reason)
	}
	svc, err := db.GetDesiredService(context.Background(), "web")
	if err != nil || svc.Image != image {
		t.Fatalf("app = %+v, %v; want image %s", svc, err, image)
	}
}

func TestNodeWaitAppliesOnReconnect(t *testing.T) {
	rt, db, cookie := seedOfflineNodeApp(t)
	id := waitForNode(t, rt, cookie)
	releaseHeldDeploys(t, rt, db)
	assertWait(t, db, id, store.DeployAttemptStatusHeld, "worker-b", "levelrail/web:1")

	list := serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/deploy-attempts", ""))
	if !strings.Contains(list.Body.String(), `"waiting_for_node":{"node":"worker-b"`) || !strings.Contains(list.Body.String(), "waiting for server worker-b") {
		t.Fatalf("history does not show the wait: %s", list.Body.String())
	}

	setWorkerOnline(t, db)
	releaseHeldDeploys(t, rt, db)
	assertWait(t, db, id, store.DeployAttemptStatusSucceeded, "Released", "levelrail/web:2")
}

func TestNodeWaitAppliesForDeployOnlyToken(t *testing.T) {
	rt, db, _ := seedOfflineNodeApp(t)
	token := seedDeployOnlyToken(t, db)
	rec := serve(rt, bearerRequest(http.MethodPost, "/api/v1/apps/web/deploys", queueWebV2, token))
	var res struct {
		DeployID string `json:"deploy_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); rec.Code != http.StatusAccepted || err != nil || res.DeployID == "" {
		t.Fatalf("queue deploy = %d %s, %v", rec.Code, rec.Body.String(), err)
	}
	setWorkerOnline(t, db)
	releaseHeldDeploys(t, rt, db)
	assertWait(t, db, res.DeployID, store.DeployAttemptStatusSucceeded, "Released", "levelrail/web:2")
}

func TestNodeWaitRechecksGatesWhenItApplies(t *testing.T) {
	for _, tc := range []struct {
		name, status, reason string
		change               func(t *testing.T, rt *Router, db *store.DB, admin *http.Cookie, requesterID, id string)
	}{
		{"freeze keeps it waiting", store.DeployAttemptStatusHeld, "worker-b", func(t *testing.T, rt *Router, _ *store.DB, admin *http.Cookie, _, _ string) {
			if rec := serve(rt, authedRequest(t, admin, http.MethodPut, "/api/v1/apps/web/deploy-freeze", alwaysFrozen())); rec.Code != http.StatusOK {
				t.Fatalf("put freeze = %d %s", rec.Code, rec.Body.String())
			}
		}},
		{"requester is gone", store.DeployAttemptStatusFailed, requesterLostDeployReason, func(t *testing.T, _ *Router, db *store.DB, _ *http.Cookie, requesterID, _ string) {
			if err := db.DeleteUser(context.Background(), requesterID); err != nil {
				t.Fatal(err)
			}
		}},
		{"newer deploy replaces it", store.DeployAttemptStatusSuperseded, store.DeployReasonSuperseded, func(t *testing.T, _ *Router, db *store.DB, _ *http.Cookie, _, _ string) {
			saveLaterAttempt(t, db, store.DeployAttemptSourceImage, store.DeployAttemptStatusSucceeded)
		}},
		{"time is up", store.DeployAttemptStatusFailed, "Expired", func(t *testing.T, _ *Router, db *store.DB, _ *http.Cookie, _, id string) {
			expireNodeWait(t, db, id)
		}},
		{"canceled", store.DeployAttemptStatusCanceled, "", func(t *testing.T, rt *Router, _ *store.DB, admin *http.Cookie, _, id string) {
			if rec := serve(rt, authedRequest(t, admin, http.MethodPost, "/api/v1/apps/web/deploys/"+id+"/cancel", "")); rec.Code != http.StatusOK {
				t.Fatalf("cancel = %d %s", rec.Code, rec.Body.String())
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, admin := seedOfflineNodeApp(t)
			requester := storeUserWithAbilitiesForTest(t, db, "deployer@example.com", []string{AbilityRead, AbilityDeploy})
			id := waitForNode(t, rt, sessionCookieForTest(t, rt, requester.ID))
			tc.change(t, rt, db, admin, requester.ID, id)
			setWorkerOnline(t, db)
			releaseHeldDeploys(t, rt, db)
			assertWait(t, db, id, tc.status, tc.reason, "levelrail/web:1")
		})
	}
}

func saveLaterAttempt(t *testing.T, db *store.DB, source, status string) {
	t.Helper()
	if err := db.SaveDeployAttempt(context.Background(), store.DeployAttempt{
		ID: "dep_later", ServiceName: "web", Image: "levelrail/web:1", Source: source, Status: status, StartedAt: time.Now().Add(time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
}

func expireNodeWait(t *testing.T, db *store.DB, id string) {
	t.Helper()
	ctx := context.Background()
	a, err := db.GetDeployAttempt(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	var hr deploy.HeldRequest
	if err := json.Unmarshal([]byte(a.HeldRequest), &hr); err != nil || hr.NodeWait == nil {
		t.Fatalf("held request = %q, %v", a.HeldRequest, err)
	}
	hr.NodeWait.ExpiresAt = time.Now().Add(-time.Minute)
	payload, _ := json.Marshal(hr)
	if moved, err := db.ParkHeldDeployForNode(ctx, id, string(payload), a.Reason); err != nil || !moved {
		t.Fatalf("expire wait = %v, %v", moved, err)
	}
}

// A restart keeps the old image, so it must not drop a waiting deploy of a new one.
func TestNodeWaitSurvivesLaterRestart(t *testing.T) {
	rt, db, cookie := seedOfflineNodeApp(t)
	id := waitForNode(t, rt, cookie)
	saveLaterAttempt(t, db, store.DeployAttemptSourceRestart, store.DeployAttemptStatusSucceeded)
	setWorkerOnline(t, db)
	releaseHeldDeploys(t, rt, db)
	assertWait(t, db, id, store.DeployAttemptStatusSucceeded, "Released", "levelrail/web:2")
}

func TestNodeWaitInProtectedEnvironmentAsksForApproval(t *testing.T) {
	rt, db, requester, _ := newProtectedSafetyRouter(t, nil)
	placeWebOnOfflineNode(t, db)
	id := waitForNode(t, rt, requester)
	ctx := context.Background()
	if pending, err := db.ListDeployApprovals(ctx, store.DeployApprovalStatusPending, "web"); err != nil || len(pending) != 0 {
		t.Fatalf("approvals while offline = %+v, %v; want none", pending, err)
	}
	setWorkerOnline(t, db)
	releaseHeldDeploys(t, rt, db)
	assertWait(t, db, id, store.DeployAttemptStatusSuperseded, "awaiting approval", "levelrail/web:1")
	pending, err := db.ListDeployApprovals(ctx, store.DeployApprovalStatusPending, "web")
	if err != nil || len(pending) != 1 || pending[0].Image != "levelrail/web:2" || pending[0].RequestedBy == "" {
		t.Fatalf("approvals = %+v, %v; want one for web:2 under its requester", pending, err)
	}
}

func TestNodeWaitRefusesOverrides(t *testing.T) {
	rt, db, cookie := seedOfflineNodeApp(t)
	rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/deploys",
		`{"image":"levelrail/web:2","queue_while_offline":true,"override_freeze":true,"override_reason":"hotfix"}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d %s, want 400", rec.Code, rec.Body.String())
	}
	if attempts, _ := db.ListDeployAttempts(context.Background(), "web"); len(attempts) != 0 {
		t.Fatalf("attempts = %+v, want none", attempts)
	}
}

func TestGitDeployWaitsForOfflineNode(t *testing.T) {
	rt, db, _ := seedOfflineNodeApp(t)
	req := deploy.HeldRequest{Kind: deploy.HeldKindGit, CommitSHA: "abc1234"}
	held, msg := rt.holdIfFrozen(context.Background(), "web", req, "web:abc1234", store.DeployAttemptSourceWebhook)
	if !held || !strings.Contains(msg, "worker-b") {
		t.Fatalf("held = %v %q, want a wait for worker-b", held, msg)
	}
	attempts, err := db.ListDeployAttempts(context.Background(), "web")
	if err != nil || len(attempts) != 1 || nodeWaitOf(attempts[0]) == nil || attempts[0].Source != store.DeployAttemptSourceWebhook {
		t.Fatalf("attempts = %+v, %v; want one waiting webhook deploy", attempts, err)
	}
	setWorkerOnline(t, db)
	if held, msg := rt.holdIfFrozen(context.Background(), "web", req, "web:abc1234", store.DeployAttemptSourceWebhook); held {
		t.Fatalf("held with the server online: %q", msg)
	}
}

// A freeze hold must not run into an offline server the moment the freeze ends.
func TestFreezeHoldTurnsIntoNodeWait(t *testing.T) {
	rt, db, _ := seedOfflineNodeApp(t)
	ctx := context.Background()
	id, err := deploy.HoldDeploy(ctx, db, "web", "levelrail/web:2", store.DeployAttemptSourceImage,
		deploy.HeldRequest{Kind: deploy.HeldKindImage, Image: "levelrail/web:2"}, deploy.FreezeStatus{})
	if err != nil {
		t.Fatal(err)
	}
	releaseHeldDeploys(t, rt, db)
	assertWait(t, db, id, store.DeployAttemptStatusHeld, store.DeployReasonNodeOffline, "levelrail/web:1")
	if a, err := db.GetDeployAttempt(ctx, id); err != nil || nodeWaitOf(*a) == nil {
		t.Fatalf("attempt = %+v, %v; want an expiring wait", a, err)
	}
	setWorkerOnline(t, db)
	releaseHeldDeploys(t, rt, db)
	assertWait(t, db, id, store.DeployAttemptStatusSucceeded, "Released", "levelrail/web:2")
}

// A build that a restart cut off may have deployed already, so it never runs twice.
func TestWaitingBuildIsNotRerunAfterRestart(t *testing.T) {
	rt, _, _ := seedOfflineNodeApp(t)
	req := deploy.HeldRequest{Kind: deploy.HeldKindBuild, NodeWait: &deploy.NodeWait{NodeName: "worker-b", ExpiresAt: time.Now().Add(time.Hour)}}
	err := rt.ReleaseHandlers()[deploy.HeldKindBuild](context.Background(), store.DeployAttempt{
		ID: "dep_1", ServiceName: "web", Status: store.DeployAttemptStatusHeld,
		Reason: store.DeployReasonFrozen + ": " + store.DeployReasonReleaseInterrupted,
	}, req)
	if err == nil || err.Error() != store.DeployErrorInterrupted {
		t.Fatalf("err = %v, want %q", err, store.DeployErrorInterrupted)
	}
}

func TestPushOutcomeNamesTheOfflineNode(t *testing.T) {
	rt, _, cookie := seedOfflineNodeApp(t)
	cw := &captureWriter{header: http.Header{}}
	rt.Handler().ServeHTTP(cw, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/deploys", queueWebV2))
	if got := pushOutcome(cw, "sha256:abc"); !strings.Contains(got, "waiting for server worker-b") {
		t.Fatalf("outcome = %q, want the wait", got)
	}
}

func TestNodeWaitKeepsWaitingWhileTheAppIsProtected(t *testing.T) {
	rt, db, cookie := seedOfflineNodeApp(t)
	ctx := context.Background()
	id := waitForNode(t, rt, cookie)
	if err := db.SetAppProtection(ctx, "web", "audit week", "root"); err != nil {
		t.Fatal(err)
	}
	setWorkerOnline(t, db)
	releaseHeldDeploys(t, rt, db)
	assertWait(t, db, id, store.DeployAttemptStatusHeld, "worker-b", "levelrail/web:1")
	if _, err := db.ClearAppProtection(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	releaseHeldDeploys(t, rt, db)
	assertWait(t, db, id, store.DeployAttemptStatusSucceeded, "Released", "levelrail/web:2")
}

// A compose app has no row of its own, so its members decide, for a freeze hold and a server wait alike.
func TestHeldDeployGateChecksComposeMembers(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, rt *Router, db *store.DB)
		want  deploy.GateVerdict
	}{
		{"nothing in the way", func(*testing.T, *Router, *store.DB) {}, deploy.GateOpen},
		{"protected member", func(t *testing.T, _ *Router, db *store.DB) {
			if err := db.SetAppProtection(ctx, "shop-db", "audit", "root"); err != nil {
				t.Fatal(err)
			}
		}, deploy.GateWait},
		{"frozen member", func(t *testing.T, _ *Router, db *store.DB) {
			scope := store.DeployFreezeScopeApp("shop-db")
			if _, err := db.ReplaceDeployFreezeWindows(ctx, scope, []store.DeployFreezeWindow{{Scope: scope, Cron: "* * * * *", Duration: time.Hour}}); err != nil {
				t.Fatal(err)
			}
		}, deploy.GateWait},
		{"unreadable members", func(_ *testing.T, rt *Router, _ *store.DB) { rt.appGroups = failingGroups{rt.appGroups} }, deploy.GateWait},
		{"shutting down", func(_ *testing.T, rt *Router, _ *store.DB) { rt.BeginShutdown() }, deploy.GateWait},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, _ := seedOfflineNodeApp(t)
			seedComposeApp(t, db)
			tc.setup(t, rt, db)
			for _, held := range []string{
				`{"kind":"git"}`,
				fmt.Sprintf(`{"kind":"git","node_wait":{"node_id":"node-b","node_name":"worker-b","expires_at":%q}}`, time.Now().Add(time.Hour).Format(time.RFC3339)),
			} {
				a := store.DeployAttempt{ID: "dep_shop", ServiceName: "shop", Status: store.DeployAttemptStatusHeld, StartedAt: time.Now(), HeldRequest: held}
				if got, why := rt.HeldDeployGate(ctx, a, false); got != tc.want {
					t.Errorf("gate for %s = %v %q, want %v", held, got, why, tc.want)
				}
			}
		})
	}
}

func TestUnreadableServerNeverDeploysNow(t *testing.T) {
	rt, db, cookie := seedOfflineNodeApp(t)
	id := waitForNode(t, rt, cookie)
	setWorkerOnline(t, db)
	rt.nodes = &erroringNodeStore{NodeStore: rt.nodes, getNodeErr: errors.New("node lookup exploded")}

	releaseHeldDeploys(t, rt, db)
	assertWait(t, db, id, store.DeployAttemptStatusHeld, "worker-b", "levelrail/web:1")
	for path, body := range map[string]string{
		"/api/v1/apps/web/deploys":                       queueWebV2,
		"/api/v1/apps/web/builds":                        `{"repo_url":"https://example.com/web.git","ref":"main"}`,
		"/api/v1/apps/web/restart":                       "",
		"/api/v1/apps/web/stop?queue_while_offline=true": "",
	} {
		if path == "/api/v1/apps/web/builds" {
			rt.builder = newGateBuilder()
		}
		if rec := serve(rt, authedRequest(t, cookie, http.MethodPost, path, body)); rec.Code != http.StatusServiceUnavailable {
			t.Errorf("POST %s = %d %s, want 503", path, rec.Code, rec.Body.String())
		}
	}
	held, msg := rt.holdIfFrozen(context.Background(), "web", deploy.HeldRequest{Kind: deploy.HeldKindGit}, "web:abc", store.DeployAttemptSourceWebhook)
	if !held || !holdCheckFailed(msg) || !strings.Contains(gatedRefusalReason(msg), "server") {
		t.Errorf("git deploy = %v %q, want a refusal the caller retries", held, msg)
	}
	if svc, err := db.GetDesiredService(context.Background(), "web"); err != nil || svc.Image != "levelrail/web:1" || svc.Suspended {
		t.Errorf("app changed: %+v, %v", svc, err)
	}
}

type failingHistoryPage struct{ *store.DB }

func (failingHistoryPage) ListDeployAttemptsPage(context.Context, string, *store.DeployAttemptKey, int) ([]store.DeployAttempt, error) {
	return nil, errors.New("history unavailable")
}

func TestUnreadableHistoryKeepsTheHeldDeploy(t *testing.T) {
	rt, db, cookie := seedOfflineNodeApp(t)
	id := waitForNode(t, rt, cookie)
	setWorkerOnline(t, db)
	readable := rt.deployAttempts
	rt.deployAttempts = failingHistoryPage{db}
	if got, why := rt.HeldDeployGate(context.Background(), attemptStatus(t, db, id), false); got != deploy.GateWait {
		t.Fatalf("gate = %v %q, want wait", got, why)
	}
	rt.deployAttempts = readable
	if got, why := rt.HeldDeployGate(context.Background(), attemptStatus(t, db, id), false); got != deploy.GateOpen {
		t.Fatalf("gate once history is readable = %v %q, want open", got, why)
	}
}

type failingAttemptSave struct{ DeploySafetyStore }

func (failingAttemptSave) SaveDeployAttempt(context.Context, store.DeployAttempt) error {
	return errors.New("save unavailable")
}

func TestGitDeployThatCannotBeHeldIsRefused(t *testing.T) {
	rt, _, _ := seedOfflineNodeApp(t)
	rt.deploySafety = failingAttemptSave{rt.deploySafety}
	held, msg := rt.holdIfFrozen(context.Background(), "web", deploy.HeldRequest{Kind: deploy.HeldKindGit}, "web:abc", store.DeployAttemptSourceWebhook)
	if !held || !holdCheckFailed(msg) {
		t.Fatalf("held = %v %q, want a refusal the caller retries", held, msg)
	}
}

func TestCancelStopsAReleasedImageDeploy(t *testing.T) {
	rt, db, cookie := seedOfflineNodeApp(t)
	id := waitForNode(t, rt, cookie)
	// The row keeps its old start time, so a cancel that does not find the deploy would call it orphaned.
	if _, err := db.ExecContext(context.Background(), `UPDATE deploy_attempts SET started_at = ? WHERE id = ?`,
		time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano), id); err != nil {
		t.Fatal(err)
	}
	setWorkerOnline(t, db)
	// The resolver answers even when canceled, so the deploy itself has to notice before it saves.
	res := &mutableResolver{digest: newDigest, gate: make(chan struct{}), entered: make(chan struct{}, 1)}
	rt.imageResolver = res
	done := make(chan struct{})
	go func() {
		defer close(done)
		r := deploy.Releaser{Store: db, Freeze: db, Handlers: rt.ReleaseHandlers(), Gate: rt.HeldDeployGate, Own: rt.OwnRelease, Logger: discardLogger()}
		_, _ = r.ReleaseDue(context.Background())
	}()
	select {
	case <-res.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("the released deploy never resolved its image")
	}
	if rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/deploys/"+id+"/cancel", "")); rec.Code != http.StatusOK {
		t.Errorf("cancel = %d %s", rec.Code, rec.Body.String())
	}
	close(res.gate)
	<-done
	assertWait(t, db, id, store.DeployAttemptStatusCanceled, "", "levelrail/web:1")
}

// A git replay builds under its own row, so canceling the held row has to stop that build's save.
func TestCommitDeployRefusesWhenTheHeldRowWasCanceled(t *testing.T) {
	rt, _, _ := seedOfflineNodeApp(t)
	rt.cancels.Register("dep_held")
	rt.cancels.Register("dep_build")
	rt.cancels.Cancel("dep_held", "alice")
	if err := rt.commitDeploy(withReplayAttempt(context.Background(), "dep_held"), "dep_build"); !errors.Is(err, deploy.ErrCanceled) {
		t.Fatalf("commit = %v, want canceled", err)
	}
	if by, ok := rt.cancels.Canceled("dep_build"); !ok || by != "alice" {
		t.Fatalf("build row canceled = %v by %q", ok, by)
	}
}

func setBuildQueue(t *testing.T, rt *Router, state string) {
	t.Helper()
	if err := rt.setBuildQueueState(context.Background(), store.BuildQueueState{State: state, Since: time.Now()}); err != nil {
		t.Fatal(err)
	}
}

func waitingBuild(t *testing.T) (*Router, *store.DB, *gateBuilder, string) {
	t.Helper()
	rt, db, cookie, gb := newQueueRouter(t)
	placeWebOnOfflineNode(t, db)
	resp := postBuild(t, rt, cookie, "web", "main")
	if resp.Status != store.DeployAttemptStatusHeld || resp.WaitingForNode == nil {
		t.Fatalf("build = %+v, want it to wait for worker-b", resp)
	}
	return rt, db, gb, resp.ID
}

func TestWaitingBuildGoesThroughTheQueue(t *testing.T) {
	rt, db, gb, id := waitingBuild(t)
	setBuildQueue(t, rt, store.BuildQueuePaused)
	setWorkerOnline(t, db)
	releaseHeldDeploys(t, rt, db)
	awaitAttemptStatus(t, db, id, store.DeployAttemptStatusQueued)
	gb.assertNoStart(t)

	setBuildQueue(t, rt, store.BuildQueueRunning)
	rt.DrainDeployQueue(context.Background())
	if got := gb.awaitStart(t); got != id {
		t.Fatalf("started %s, want the attempt that waited (%s)", got, id)
	}
	gb.release <- struct{}{}
	awaitAttemptStatus(t, db, id, store.DeployAttemptStatusSucceeded)
}

// What changed while the build sat in the queue is checked again when it starts.
func TestQueuedWaitingBuildRechecksBeforeItRuns(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		change     func(t *testing.T, db *store.DB)
	}{
		// A protected app keeps its queued deploy waiting until it is unprotected.
		{"app protected", store.DeployAttemptStatusQueued, func(t *testing.T, db *store.DB) {
			if err := db.SetAppProtection(context.Background(), "web", "audit", "root"); err != nil {
				t.Fatal(err)
			}
		}},
		{"newer deploy ran", store.DeployAttemptStatusSuperseded, func(t *testing.T, db *store.DB) {
			saveLaterAttempt(t, db, store.DeployAttemptSourceImage, store.DeployAttemptStatusSucceeded)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, gb, id := waitingBuild(t)
			asked := attemptStatus(t, db, id).StartedAt
			setBuildQueue(t, rt, store.BuildQueuePaused)
			setWorkerOnline(t, db)
			releaseHeldDeploys(t, rt, db)
			awaitAttemptStatus(t, db, id, store.DeployAttemptStatusQueued)
			tc.change(t, db)
			setBuildQueue(t, rt, store.BuildQueueRunning)
			rt.DrainDeployQueue(context.Background())
			a := awaitAttemptStatus(t, db, id, tc.want)
			gb.assertNoStart(t)
			if hr, ok := queuedRequest(a); tc.want == store.DeployAttemptStatusQueued && (!a.StartedAt.Equal(asked) || !ok || hr.NodeWait == nil) {
				t.Fatalf("attempt = %+v, want the original wait and start time %s", a, asked)
			}
		})
	}
}

func TestWaitedBuildAccessUsesWhatTheRequesterMayDoNow(t *testing.T) {
	f := newTeamFixture(t)
	rt, db, ctx := f.rt, f.db, context.Background()
	const own = "https://example.com/org/web.git"
	if err := db.SaveGitSource(ctx, store.GitSource{ServiceName: appB, RepoURL: own, Branch: "main", BuildType: "dockerfile"}); err != nil {
		t.Fatal(err)
	}
	abilities := []string{AbilityRead, AbilityReadSensitive, AbilityDeploy}
	user := func(email, team string) string {
		u, err := rt.createLocalUserInTeam(ctx, email, "", teamMatrixPassword, abilities, team, store.TeamRoleAdmin)
		if err != nil {
			t.Fatal(err)
		}
		return u.ID
	}
	instance, tenant, reduced := user("instance@build.test", store.DefaultTeamID), user("tenant@build.test", teamB), user("reduced@build.test", store.DefaultTeamID)
	if err := db.UpdateUserAbilities(ctx, reduced, []string{AbilityRead, AbilityDeploy}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, requester, repo string
		fromCache, stored     bool
		private               bool
		refusal               string
	}{
		{"keeps private access", instance, own, false, true, true, ""},
		{"never adds private access", instance, own, false, false, false, ""},
		{"sensitive read removed", reduced, own, false, true, false, ""},
		{"cached source without sensitive read", reduced, own, true, true, false, "from_cache"},
		{"tenant loses the app token", tenant, own, false, true, false, ""},
		{"tenant on another repository", tenant, "https://example.com/org/other.git", false, true, false, "connected git source"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body, err := json.Marshal(triggerBuildRequest{RepoURL: tc.repo, Ref: "main", FromCache: tc.fromCache})
			if err != nil {
				t.Fatal(err)
			}
			got, err := rt.waitedBuildAccess(ctx, appB, deploy.HeldRequest{
				Kind: deploy.HeldKindBuild, Build: body, AllowPrivateRepoAuth: tc.stored, RequestedByType: store.PrincipalTypeUser, RequestedBy: tc.requester,
			})
			if tc.refusal != "" {
				if err == nil || errors.Is(err, deploy.ErrDeferred) || !strings.Contains(err.Error(), tc.refusal) {
					t.Fatalf("err = %v, want a refusal naming %q", err, tc.refusal)
				}
				return
			}
			if err != nil || got.AllowPrivateRepoAuth != tc.private {
				t.Fatalf("private access = %v, %v; want %v", got.AllowPrivateRepoAuth, err, tc.private)
			}
		})
	}
	rt.gitSources = failingGitSources{rt.gitSources}
	body, _ := json.Marshal(triggerBuildRequest{RepoURL: own, Ref: "main"})
	if _, err := rt.waitedBuildAccess(ctx, appB, deploy.HeldRequest{Build: body, RequestedByType: store.PrincipalTypeUser, RequestedBy: tenant}); !errors.Is(err, deploy.ErrDeferred) {
		t.Fatalf("unreadable git source = %v, want deferred", err)
	}
}

func TestWaitedImageDeployRechecksMigrationLint(t *testing.T) {
	rt, db, cookie := seedOfflineNodeApp(t)
	ctx := context.Background()
	id := waitForNode(t, rt, cookie)
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	svc.Hooks = &store.ServiceHooks{PreDeploy: `psql -c "truncate a"`}
	if err := db.SaveDesiredService(ctx, *svc); err != nil {
		t.Fatal(err)
	}
	if rec := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/settings/runtime/"+runtimesettings.KeyMigrationLintMode, `{"value":"block"}`)); rec.Code != http.StatusOK {
		t.Fatalf("set block = %d %s", rec.Code, rec.Body.String())
	}
	setWorkerOnline(t, db)
	releaseHeldDeploys(t, rt, db)
	assertWait(t, db, id, store.DeployAttemptStatusFailed, "migration safety check blocked", "levelrail/web:1")
}

func TestCancelWinsOverABuildGoingBackToWaiting(t *testing.T) {
	rt, db, _, id := waitingBuild(t)
	ctx := context.Background()
	if ok, err := db.TransitionDeployAttempt(ctx, id, store.DeployAttemptStatusHeld, store.DeployAttemptStatusRunning, ""); err != nil || !ok {
		t.Fatalf("start = %v, %v", ok, err)
	}
	rt.cancels.Register(id)
	rt.cancels.Cancel(id, "alice")
	if !rt.settleWaitingBuild(ctx, attemptStatus(t, db, id), fmt.Errorf("%w: disk is full", deploy.ErrDeferred)) {
		t.Fatal("a canceled build was not settled")
	}
	if got := attemptStatus(t, db, id); got.Status != store.DeployAttemptStatusCanceled {
		t.Fatalf("attempt = %q, want canceled", got.Status)
	}
}

// noteFailStore accepts every deploy write but cannot save a note.
type noteFailStore struct{ *store.DB }

func (noteFailStore) SetDeployNote(context.Context, string, string, string, string) error {
	return errors.New("disk full")
}

// A deploy that waits for its server must say when its message was lost, and keep waiting.
func TestNodeWaitReportsALostDeployMessage(t *testing.T) {
	for _, tc := range []struct{ kind, path, body string }{
		{"image", "deploys", strings.TrimSuffix(queueWebV2, "}") + `,"message":"fix checkout"}`},
		{"build", "builds", `{"repo_url":"https://example.com/web.git","ref":"main","message":"fix checkout"}`},
	} {
		for _, fails := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/fails=%v", tc.kind, fails), func(t *testing.T) {
				rt, db, cookie, _ := newQueueRouter(t)
				placeWebOnOfflineNode(t, db)
				want := ""
				if fails {
					rt.deployAttempts, want = noteFailStore{db}, deployMessageUnsaved
				}
				rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/"+tc.path, tc.body))
				var res struct {
					Warning        string            `json:"warning"`
					WaitingForNode *nodeWaitResource `json:"waiting_for_node"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &res); rec.Code != http.StatusAccepted || err != nil || res.WaitingForNode == nil {
					t.Fatalf("deploy = %d %s, %v, want it to wait", rec.Code, rec.Body.String(), err)
				}
				if res.Warning != want {
					t.Errorf("warning = %q, want %q", res.Warning, want)
				}
				list := serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/deploy-attempts", "")).Body.String()
				if saved := strings.Contains(list, `"note":"fix checkout"`); saved == fails {
					t.Errorf("note saved = %v: %s", saved, list)
				}
			})
		}
	}
}
