package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/failure"
	"github.com/glincker/levelrail/internal/store"
)

func gitPushRouter(t *testing.T) (*Router, *store.DB, gitSourceResource, *fakeBuilder, *[]fakeGitSourceFetchCall) {
	t.Helper()
	rt, db := newTestRouterWithGitSourceSecrets(t, newFakeGitSourceSecrets())
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	created := connectGitSource(t, rt, cookie, `{"repo_url":"https://github.com/org/web.git","branch":"main","build_type":"dockerfile"}`)
	calls := &[]fakeGitSourceFetchCall{}
	rt.gitSourceFetch = newFakeGitSourceFetch(calls, t.TempDir(), new(bool), nil)
	fb := &fakeBuilder{tag: "web:sha1"}
	rt.builder = fb
	return rt, db, created, fb, calls
}

func pushOnce(t *testing.T, rt *Router, created gitSourceResource) *httptest.ResponseRecorder {
	t.Helper()
	body := pushBody("refs/heads/main")
	return postGitWebhook(t, rt, "X-Hub-Signature-256", sign([]byte(created.WebhookSecret), body), body, nil)
}

func TestEnvContractGit_WebhookPush(t *testing.T) {
	rt, db, created, fb, fetches := gitPushRouter(t)
	requireEnvKey(t, db, "NEED_ME")

	setEnvContractMode(rt, db, "block")
	rec := pushOnce(t, rt, created)
	if rec.Code < 400 {
		t.Fatalf("block push = %d %s, want a refusal", rec.Code, rec.Body.String())
	}
	if fb.calls != 0 || len(*fetches) != 0 {
		t.Fatalf("blocked push built: builder=%d fetch=%d", fb.calls, len(*fetches))
	}
	attempts, err := db.ListDeployAttempts(context.Background(), "web")
	if err != nil || len(attempts) != 1 {
		t.Fatalf("attempts = %+v err=%v, want one failed attempt", attempts, err)
	}
	a := attempts[0]
	if a.Status != store.DeployAttemptStatusFailed || !strings.Contains(a.Error, "NEED_ME") {
		t.Fatalf("attempt = %s %q, want failed naming NEED_ME", a.Status, a.Error)
	}
	if f, ok := failure.Classify(attemptFailureInput(a, ""), failureOptions()); !ok || f.Code != failure.CodeEnvContractBlocked {
		t.Fatalf("failure class = %+v ok=%v", f, ok)
	}
	if n := contractEvents(t, db, "web"); n != 1 {
		t.Fatalf("block events = %d, want 1", n)
	}

	setEnvContractMode(rt, db, "warn")
	if rec = pushOnce(t, rt, created); rec.Code != http.StatusOK {
		t.Fatalf("warn push = %d %s", rec.Code, rec.Body.String())
	}
	if fb.calls != 1 {
		t.Fatalf("warn push built %d times, want 1", fb.calls)
	}
}

func TestEnvContractGit_ReplayHeldGit(t *testing.T) {
	rt, db, _, fb, _ := gitPushRouter(t)
	requireEnvKey(t, db, "NEED_ME")
	hr := deploy.HeldRequest{Kind: deploy.HeldKindGit, CheckoutRef: "sha1", CommitLabel: "sha1", CommitSHA: "sha1", Branch: "main"}
	a := store.DeployAttempt{ID: "held1", ServiceName: "web"}

	setEnvContractMode(rt, db, "block")
	if err := rt.ReleaseHandlers()[deploy.HeldKindGit](context.Background(), a, hr); err == nil || !strings.Contains(err.Error(), "NEED_ME") {
		t.Fatalf("block replay err = %v, want a refusal naming NEED_ME", err)
	}
	if fb.calls != 0 {
		t.Fatalf("blocked replay built %d times", fb.calls)
	}

	setEnvContractMode(rt, db, "warn")
	if err := rt.ReleaseHandlers()[deploy.HeldKindGit](context.Background(), a, hr); err != nil {
		t.Fatalf("warn replay: %v", err)
	}
	if fb.calls != 1 {
		t.Fatalf("warn replay built %d times, want 1", fb.calls)
	}
}

// Queued, git-pushed and held-push builds all end in runManualBuild.
func TestEnvContractGit_QueuedManualBuild(t *testing.T) {
	rt, db, _, fb, _ := gitPushRouter(t)
	requireEnvKey(t, db, "NEED_ME")
	svc, err := db.GetDesiredService(t.Context(), "web")
	if err != nil {
		t.Fatal(err)
	}
	run := func() {
		rt.runManualBuild(rt.beginManualBuild(context.Background(), *svc, deploy.Request{ServiceName: "web", CommitSHA: "sha1", ImageRepo: "web"}, "image", store.DeployAttemptSourceGitPush, "", "", false))
	}

	setEnvContractMode(rt, db, "block")
	run()
	if fb.calls != 0 {
		t.Fatalf("blocked manual build deployed %d times", fb.calls)
	}
	attempts, _ := db.ListDeployAttempts(context.Background(), "web")
	if len(attempts) != 1 || attempts[0].Status != store.DeployAttemptStatusFailed || !strings.Contains(attempts[0].Error, "NEED_ME") {
		t.Fatalf("attempts = %+v, want one failed naming NEED_ME", attempts)
	}

	setEnvContractMode(rt, db, "warn")
	run()
	if fb.calls != 1 {
		t.Fatalf("warn manual build deployed %d times, want 1", fb.calls)
	}
}

func TestEnvContractGit_DeploySpecInlineSecretSatisfiesKey(t *testing.T) {
	builder := &fakeBuilder{tag: "img:sha"}
	rt, db := newTestRouterWithBuilderAndSecrets(t, builder, newFakeFetch("/tmp/checkout", nil), &fakeSecretSetter{})
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredService(t.Context(), store.DesiredService{Name: "myapp-web", Image: "img:old", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	requireEnvKeyFor(t, db, "myapp-web", "NEED_ME")
	setEnvContractMode(rt, db, "block")
	rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/myapp/deploy-spec", `{"repo_url":"https://example.com/org/app.git","ref":"main","services":{"web":{"build":{"type":"dockerfile"},"port":3000,"env":{"NEED_ME":{"secret":true,"value":"sk-abc"}}}}}`))
	if rec.Code == http.StatusConflict && strings.Contains(rec.Body.String(), "env_contract_blocked") {
		t.Fatalf("deploy-spec with the key as an inline secret was blocked: %s", rec.Body.String())
	}
}
