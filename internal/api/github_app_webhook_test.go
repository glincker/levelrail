package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

const appHookSecret = "app-hook-secret"

type appHookOpts struct {
	secret, delivery, repo, sender string
	installation                   int64
}

func newAppWebhookFixture(t *testing.T) (*prCmdFixture, *fakeGitHubAppSecrets) {
	t.Helper()
	f, _ := newCheckRerunFixture(t, "")
	secrets, ok := f.rt.githubAppSecrets.(*fakeGitHubAppSecrets)
	if !ok {
		t.Fatal("unexpected secrets fake")
	}
	ctx := context.Background()
	if err := secrets.SetValue(ctx, store.GitHubAppSecretsKey(), "webhook_secret", appHookSecret); err != nil {
		t.Fatal(err)
	}
	for id, login := range map[int64]string{9: "org", 11: "other"} {
		if err := f.db.UpsertGitHubAppInstallation(ctx, id, login, "organization"); err != nil {
			t.Fatal(err)
		}
	}
	return f, secrets
}

func (f *prCmdFixture) appHook(o appHookOpts) *httptest.ResponseRecorder {
	if o.secret == "" {
		o.secret = appHookSecret
	}
	if o.repo == "" {
		o.repo = "org/web"
	}
	if o.sender == "" {
		o.sender = "octo"
	}
	if o.installation == 0 {
		o.installation = 9
	}
	body, _ := json.Marshal(map[string]any{
		"action": "rerequested", "check_run": map[string]any{"id": 55, "head_sha": "sha1"},
		"sender": map[string]any{"login": o.sender, "type": "User"}, "repository": map[string]any{"full_name": o.repo},
		"installation": map[string]any{"id": o.installation},
	})
	req := httptest.NewRequest(http.MethodPost, githubHookPath, bytes.NewReader(body))
	req.Header.Set("X-GitHub-Event", "check_run")
	req.Header.Set("X-GitHub-Delivery", o.delivery)
	req.Header.Set("X-Hub-Signature-256", sign([]byte(o.secret), body))
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, req)
	return rec
}

func TestGitHubAppWebhook_RerunsOnceAndRejectsReplay(t *testing.T) {
	f, _ := newAppWebhookFixture(t)
	if rec := f.appHook(appHookOpts{delivery: "d1"}); rec.Code != http.StatusAccepted {
		t.Fatalf("rerequest: %d %s", rec.Code, rec.Body.String())
	}
	for _, id := range []string{"d1", "d2"} {
		if rec := f.appHook(appHookOpts{delivery: id}); rec.Code != http.StatusOK {
			t.Fatalf("replay %s: %d %s", id, rec.Code, rec.Body.String())
		}
	}
	if got := len(checkRuns(t, f)); got != 2 {
		t.Fatalf("runs = %d, want 2", got)
	}
}

func TestGitHubAppWebhook_ForgedSignatureAndMissingSecret(t *testing.T) {
	f, secrets := newAppWebhookFixture(t)
	if rec := f.appHook(appHookOpts{delivery: "d1", secret: "wrong"}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("forged: %d", rec.Code)
	}
	if rec := f.appHook(appHookOpts{delivery: "d2", secret: f.secret}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("per app secret: %d", rec.Code)
	}
	if err := secrets.DeleteAll(context.Background(), store.GitHubAppSecretsKey()); err != nil {
		t.Fatal(err)
	}
	if rec := f.appHook(appHookOpts{delivery: "d3"}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing secret: %d", rec.Code)
	}
	if got := len(checkRuns(t, f)); got != 1 {
		t.Fatalf("runs = %d, want 1", got)
	}
}

func TestGitHubAppWebhook_DisconnectedAppRejected(t *testing.T) {
	f, _ := newAppWebhookFixture(t)
	if err := f.db.DeleteGitHubAppConnection(context.Background()); err != nil {
		t.Fatal(err)
	}
	if rec := f.appHook(appHookOpts{delivery: "d1"}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("disconnected: %d", rec.Code)
	}
}

func TestGitHubAppWebhook_WrongInstallationOrRepository(t *testing.T) {
	f, _ := newAppWebhookFixture(t)
	for i, o := range []appHookOpts{
		{delivery: "d1", installation: 11},
		{delivery: "d2", installation: 999},
		{delivery: "d3", repo: "org/api"},
		{delivery: "d4", repo: "other/web", installation: 11},
	} {
		if rec := f.appHook(o); rec.Code != http.StatusOK || rec.Body.String() != githubHookIgnored {
			t.Fatalf("case %d: %d %s", i, rec.Code, rec.Body.String())
		}
	}
	f.appHook(appHookOpts{delivery: "d5", sender: "stranger"})
	if got := len(checkRuns(t, f)); got != 1 {
		t.Fatalf("runs = %d, want 1", got)
	}
}

func TestGitHubAppWebhook_StatusReportsReadiness(t *testing.T) {
	f, _ := newAppWebhookFixture(t)
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, authedRequest(t, loginTestSession(t, f.rt, f.db), http.MethodGet, "/api/v1/github-app", ""))
	if !bytes.Contains(rec.Body.Bytes(), []byte(`"webhook_ready":true`)) {
		t.Fatalf("status: %d %s", rec.Code, rec.Body.String())
	}
}
