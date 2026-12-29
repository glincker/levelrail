package api

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// A fresh process has no in-memory claim, and the sender controls every header.
func TestGitWebhook_ReplayRefusedFromDeliveryLog(t *testing.T) {
	rt, db := newTestRouterWithGitSourceSecrets(t, newFakeGitSourceSecrets())
	seedApp(t, db, "web")
	created := connectGitSource(t, rt, loginTestSession(t, rt, db), `{"repo_url":"https://github.com/org/web.git","branch":"main"}`)
	builder := &fakeBuilder{tag: "web:sha1"}
	rt.builder = builder
	body := pushBody("refs/heads/main")
	if err := db.SaveWebhookDelivery(t.Context(), store.WebhookDelivery{
		ID: "whd_1", ServiceName: "web", Provider: "github", EventType: "push", SignatureValid: true, Matched: true,
		StatusCode: http.StatusAccepted, Payload: body, AttemptID: "att_1", DeliveryID: "first", ReceivedAt: time.Now(),
	}); err != nil {
		t.Fatalf("seed delivery: %v", err)
	}

	rec := postGitWebhook(t, rt, "X-Hub-Signature-256", sign([]byte(created.WebhookSecret), body), body,
		map[string]string{"X-GitHub-Event": "other", "X-GitHub-Delivery": "second"})
	if !strings.Contains(rec.Body.String(), webhookNoteReplayedBody) || builder.calls != 0 {
		t.Fatalf("status = %d, body = %q, builds = %d, want a replay refusal", rec.Code, rec.Body.String(), builder.calls)
	}
}

func TestGitWebhook_SharedTokenRefusedForSigningHost(t *testing.T) {
	for _, repo := range []string{"https://github.com/org/web.git", "https://bitbucket.org/org/web.git", "https://codeberg.org/org/web.git"} {
		rt, created := newConnectedGitSourceRouter(t, `{"repo_url":"`+repo+`","branch":"main"}`)
		rec := postGitWebhook(t, rt, "X-Gitlab-Token", created.WebhookSecret, pushBody("refs/heads/main"), nil)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: status = %d, want %d", repo, rec.Code, http.StatusUnauthorized)
		}
	}
}
