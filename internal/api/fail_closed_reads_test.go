package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/autoscale"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
)

// failingQueueReads fails the running or the queued attempt list.
type failingQueueReads struct {
	*store.DB
	running, queued bool
}

func (f failingQueueReads) ListRunningDeployAttempts(ctx context.Context) ([]store.DeployAttempt, error) {
	if f.running {
		return nil, errReadFailed
	}
	return f.DB.ListRunningDeployAttempts(ctx)
}

func (f failingQueueReads) ListQueuedDeployAttempts(ctx context.Context) ([]store.DeployAttempt, error) {
	if f.queued {
		return nil, errReadFailed
	}
	return f.DB.ListQueuedDeployAttempts(ctx)
}

// failingQueueSave fails only the save of a queued attempt.
type failingQueueSave struct{ *store.DB }

func (f failingQueueSave) SaveDeployAttempt(ctx context.Context, a store.DeployAttempt) error {
	if a.Status == store.DeployAttemptStatusQueued {
		return errReadFailed
	}
	return f.DB.SaveDeployAttempt(ctx, a)
}

func saveRunningAttempt(t *testing.T, db *store.DB) {
	t.Helper()
	if err := db.SaveDeployAttempt(context.Background(), store.DeployAttempt{ID: "att_running", ServiceName: "web", Image: "web:old", CommitSHA: "old", Status: store.DeployAttemptStatusRunning, StartedAt: time.Now().Add(-time.Second)}); err != nil {
		t.Fatal(err)
	}
}

type failingAutoscalePolicy struct{ *store.DB }

func (failingAutoscalePolicy) GetAutoscalePolicy(context.Context, string) (autoscale.Policy, error) {
	return autoscale.Policy{}, errReadFailed
}

func TestGitPush_UnreadableFreezeRefusesPush(t *testing.T) {
	e := newPushEnv(t)
	e.rt.deploySafety = brokenFreezeStore{e.db}
	token := e.issue(t, "web")
	repo, _ := pushWorkRepo(t, map[string]string{"hello.txt": "one"})
	_ = pushTo(repo, e.remoteURL("web"), token, "refs/heads/main:refs/heads/main")
	if n := e.b.callCount(); n != 0 {
		t.Fatalf("builder ran %d times with an unreadable freeze", n)
	}
	if got := e.rt.gitPushBlockedReason(context.Background(), "web"); got != "freeze check unavailable, push again" {
		t.Fatalf("reason = %q", got)
	}
}

func TestRunningDeployCheck_UnreadableHistory(t *testing.T) {
	rt, db, _ := newSafetyRouter(t, nil)
	ctx := context.Background()
	if rt.hasRunningDeployAttempt(ctx, "web") {
		t.Fatal("idle app reported as running")
	}
	rt.deployAttempts = failingDeployAttempts{db}
	if !rt.hasRunningDeployAttempt(ctx, "web") {
		t.Error("gate let a deploy through on a failed read")
	}
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	if got := rt.imageUpdateSkipReason(ctx, *svc); got != "could not check for a running deploy" {
		t.Errorf("image update reason = %q", got)
	}
	if msg, err := rt.releaseGroupGates(ctx, *svc, false); err == nil || msg != "" {
		t.Errorf("release group gate = %q, %v; want the read error", msg, err)
	}
}

func TestAutoPromoteEvaluation_UnreadableHistoryIsAnError(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	seedPromotionFixture(t, db)
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_stg", ProjectID: "proj_1", Name: "staging", Kind: store.EnvironmentKindUAT, SortOrder: 20, CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	order := 30
	if err := db.UpdateEnvironment(ctx, "env_prod", store.EnvironmentPatch{SortOrder: &order}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, "web-staging", "env_stg"); err != nil {
		t.Fatal(err)
	}
	s := store.AppAutoPromote{AppName: "web-staging", TargetApp: "web-prod", Enabled: true}
	if _, err := rt.evaluateAutoPromote(ctx, db, s); err != nil {
		t.Fatalf("readable history: %v", err)
	}
	rt.deployAttempts = failingDeployAttempts{db}
	if _, err := rt.evaluateAutoPromote(ctx, db, s); err == nil || !strings.Contains(err.Error(), "check running deploy") {
		t.Fatalf("err = %v, want the read error", err)
	}
}

func TestDeployQueue_UnreadableListQueuesPushThenRunsIt(t *testing.T) {
	for name, broken := range map[string]failingQueueReads{
		"running list": {running: true},
		"queued list":  {queued: true},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, gb, gs := newWebhookQueueRouter(t)
			ctx := context.Background()
			broken.DB = db
			rt.deploySafety = broken
			status, msg := rt.processGitPushWebhookPayload(ctx, "web", gs, pushPayload("bbb"), http.Header{})
			if status != http.StatusAccepted || !strings.HasPrefix(msg, "deploy queued:") {
				t.Fatalf("push = %d %q, want it queued", status, msg)
			}
			rt.DrainDeployQueue(ctx)
			gb.assertNoStart(t)

			rt.deploySafety = db
			rt.DrainDeployQueue(ctx)
			id := gb.awaitStart(t)
			gb.release <- struct{}{}
			awaitAttemptStatus(t, db, id, store.DeployAttemptStatusSucceeded)
		})
	}
}

func TestSetAppEgressPolicy_UnreadableAppIsRefused(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)
	put := func(app string) int {
		return serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/"+app+"/egress-policy", `{"mode":"allowlist","allow":[{"host":"api.example.com","port":443}]}`)).Code
	}
	if got := put("ghost"); got != http.StatusNotFound {
		t.Errorf("missing app = %d, want 404", got)
	}
	rt.apps = &erroringAppStore{AppStore: db, getDesiredServiceErr: errReadFailed}
	if got := put("web"); got != http.StatusInternalServerError {
		t.Errorf("unreadable app = %d, want 500", got)
	}
	svc, err := db.GetDesiredService(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	if svc.Egress != nil {
		t.Errorf("policy was stored: %+v", svc.Egress)
	}
}

func TestComposeResize_UnreadableAutoscalePolicyIsRefused(t *testing.T) {
	rt, db := newTestRouter(t)
	seedComposeApp(t, db)
	svc, err := db.GetDesiredService(context.Background(), "shop-web")
	if err != nil {
		t.Fatal(err)
	}
	admit := func() (bool, int) {
		rec := httptest.NewRecorder()
		r := httptest.NewRequestWithContext(context.Background(), http.MethodPut, "/", nil)
		return rt.admitComposeResize(rec, r, "shop", *svc, *svc, 2), rec.Code
	}
	if ok, code := admit(); !ok {
		t.Fatalf("no policy: refused with %d", code)
	}
	rt.apps = failingAutoscalePolicy{db}
	if ok, code := admit(); ok || code != http.StatusInternalServerError {
		t.Fatalf("unreadable policy: ok=%v code=%d, want a 500", ok, code)
	}
}

func TestQueueIfBusy_BlockedDeployThatCannotQueueIsRefused(t *testing.T) {
	for name, breakIt := range map[string]func(*Router, *store.DB){
		"app load": func(rt *Router, db *store.DB) {
			rt.apps = &erroringAppStore{AppStore: db, getDesiredServiceErr: errReadFailed}
		},
		"enqueue": func(rt *Router, db *store.DB) { rt.deployAttempts = failingQueueSave{db} },
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, _, gs := newWebhookQueueRouter(t)
			saveRunningAttempt(t, db)
			breakIt(rt, db)
			handled, status, msg, release := rt.queueIfBusy(context.Background(), "web", gs, deploy.HeldRequest{Kind: deploy.HeldKindGit, CommitSHA: "bbb"}, "web:bbb")
			release()
			if !handled || status != http.StatusServiceUnavailable || !holdCheckFailed(msg) {
				t.Fatalf("queueIfBusy = %v %d %q, want a retryable refusal", handled, status, msg)
			}
		})
	}
}

func TestWebhooks_BlockedDeployThatCannotQueueAnswers503(t *testing.T) {
	const sha = "1111111111111111111111111111111111111111"
	for name, deliver := range map[string]func(*Router, store.GitSource) (int, string){
		"push": func(rt *Router, gs store.GitSource) (int, string) {
			return rt.processGitPushWebhookPayload(context.Background(), "web", gs, pushPayload("bbb"), http.Header{})
		},
		"release tag": func(rt *Router, gs store.GitSource) (int, string) {
			return rt.deployReleaseTag(context.Background(), "web", gs, "v1.0.0", sha)
		},
		"forge release": func(rt *Router, gs store.GitSource) (int, string) {
			gs.TriggerMode = "release"
			return rt.processForgeReleaseEvent(context.Background(), "web", gs, "gitlab", []byte(`{"object_kind":"release","action":"create","tag":"v1.0.0","commit":{"id":"`+sha+`"}}`))
		},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, gb, gs := newWebhookQueueRouter(t)
			ctx := context.Background()
			rt.gitRel = db
			if err := db.NoteGitSourceHead(ctx, "web", "aaa", time.Now(), false); err != nil {
				t.Fatal(err)
			}
			saveRunningAttempt(t, db)
			rt.deployAttempts = failingQueueSave{db}
			if status, msg := deliver(rt, gs); status != http.StatusServiceUnavailable || !strings.HasPrefix(msg, queueFailedPrefix) {
				t.Fatalf("delivery = %d %q, want 503", status, msg)
			}
			gb.assertNoStart(t)
			if rel, err := db.GetGitSourceReliability(ctx, "web"); err != nil || rel.LastSeenHead != "aaa" {
				t.Fatalf("head = %q, %v; want it left for the poller", rel.LastSeenHead, err)
			}
			rt.deployAttempts = db
			if status, msg := deliver(rt, gs); status != http.StatusAccepted {
				t.Fatalf("redelivery = %d %q, want it queued", status, msg)
			}
		})
	}
}

func TestCIGate_BlockedDeployThatCannotQueueIsRecorded(t *testing.T) {
	for name, start := range map[string]func(*Router){
		"push": func(rt *Router) {
			rt.processGitPushWebhookPayload(context.Background(), "web", gatedPushSource(), gitLabPushBodyBefore(gateSHA, gateSHA2), http.Header{})
		},
		"branch deploy": func(rt *Router) {
			rt.startGatedBranchDeploy(context.Background(), "web", gatedPushSource(), gateSHA, store.DeployAttemptSourceWebhook)
		},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, fake, log := gateWebhookRigSafety(t)
			ctx := context.Background()
			fake.set(`[{"name":"test","status":"success"}]`)
			if err := db.NoteGitSourceHead(ctx, "web", gateSHA2, time.Now(), false); err != nil {
				t.Fatal(err)
			}
			saveRunningAttempt(t, db)
			rt.deployAttempts = failingQueueSave{db}
			start(rt)
			waitGateBackground(t, rt)
			if anyCheckout(log, 200*time.Millisecond) {
				t.Fatalf("a blocked deploy ran: %v", log.seen())
			}
			attempts, err := db.ListDeployAttempts(ctx, "web")
			if err != nil {
				t.Fatal(err)
			}
			recorded := false
			for _, a := range attempts {
				recorded = recorded || strings.Contains(a.Error, "could not be queued")
			}
			if !recorded {
				t.Errorf("no failed attempt explains the refusal: %+v", attempts)
			}
			if rel, err := db.GetGitSourceReliability(ctx, "web"); err != nil || rel.LastSeenHead != gateSHA2 {
				t.Errorf("head = %q, %v; want it left for the poller", rel.LastSeenHead, err)
			}
		})
	}
}
