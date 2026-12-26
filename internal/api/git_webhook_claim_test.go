package api

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/store"
)

func TestWebhookClaimHeldWhileRunning(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	window := time.Minute
	var s webhookBodySeen
	s.claim("k", t0, window)
	s.hold("k")
	if s.claim("k", t0.Add(time.Hour), window) {
		t.Fatal("running claim expired")
	}
	done := t0.Add(2 * time.Hour)
	s.finish("k", done)
	if s.claim("k", done.Add(window-time.Second), window) {
		t.Fatal("window did not start when work finished")
	}
	if !s.claim("k", done.Add(window), window) {
		t.Fatal("finished claim never expired")
	}
}

func TestHandleGitPushWebhook_RedeliveryDuringLongBuildIgnored(t *testing.T) {
	t.Setenv("APP_WEBHOOK_REPLAY_WINDOW", "1ns")
	rt, created := newConnectedGitSourceRouter(t, `{"repo_url":"https://github.com/org/web.git","branch":"main","build_type":"dockerfile"}`)
	body := pushBody("refs/heads/main")
	sig := sign([]byte(created.WebhookSecret), body)
	hdrs := map[string]string{"X-GitHub-Delivery": "same-id"}
	var calls []fakeGitSourceFetchCall
	fetch := newFakeGitSourceFetch(&calls, t.TempDir(), new(bool), nil)
	var redelivery *httptest.ResponseRecorder
	rt.gitSourceFetch = func(ctx context.Context, repoURL, sha, token string) (string, func(), error) {
		if redelivery == nil {
			redelivery = httptest.NewRecorder()
			time.Sleep(time.Millisecond)
			redelivery = postGitWebhook(t, rt, "X-Hub-Signature-256", sig, body, hdrs)
		}
		return fetch(ctx, repoURL, sha, token)
	}
	fb := &fakeBuilder{tag: "web:sha"}
	rt.builder = fb

	requireStatusOK(t, postGitWebhook(t, rt, "X-Hub-Signature-256", sig, body, hdrs))
	if redelivery == nil || !strings.Contains(redelivery.Body.String(), webhookNoteReplayedBody) {
		t.Fatalf("redelivery during build was not ignored: fetches=%d body=%q", len(calls), redelivery.Body)
	}
	if fb.calls != 1 {
		t.Errorf("builder called %d times, want 1", fb.calls)
	}
}

func TestWebhookWorkTimeoutCoversBuilds(t *testing.T) {
	t.Setenv(envWebhookWorkTimeout, "1h")
	t.Setenv(build.EnvBuildTimeout, "3h")
	rt, _ := newConnectedGitSourceRouter(t, `{"repo_url":"https://github.com/org/web.git","branch":"main","build_type":"dockerfile"}`)
	gs := store.GitSource{AdditionalServices: map[string]store.GitSourceBuild{"worker": {}}}
	if got := rt.webhookWorkTimeout(t.Context(), "web", gs); got <= 6*time.Hour {
		t.Errorf("timeout = %v, want over 6h", got)
	}
	t.Setenv(build.EnvBuildTimeout, "1m")
	t.Setenv(envWebhookWorkTimeout, "48h")
	if got := rt.webhookWorkTimeout(t.Context(), "web", gs); got != 48*time.Hour {
		t.Errorf("timeout = %v, want the larger env value", got)
	}
}
