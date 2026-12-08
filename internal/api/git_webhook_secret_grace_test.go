package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type deletableGitSourceSecrets struct{ *fakeGitSourceSecrets }

func (f deletableGitSourceSecrets) DeleteValue(_ context.Context, serviceName, envKey string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.values[serviceName], envKey)
	return nil
}

func TestGitWebhookSecretGrace(t *testing.T) {
	fake := newFakeGitSourceSecrets()
	rt, db := newTestRouterWithGitSourceSecrets(t, deletableGitSourceSecrets{fake})
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	oldSecret := connectGitSource(t, rt, cookie, `{"repo_url":"https://github.com/org/web.git"}`).WebhookSecret

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/git-source/rotate-webhook-secret", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("rotate = %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), oldSecret) {
		t.Fatal("rotate response leaked the old secret")
	}
	var rotated gitSourceResource
	if err := json.Unmarshal(rec.Body.Bytes(), &rotated); err != nil || rotated.WebhookSecret == "" || rotated.WebhookSecret == oldSecret {
		t.Fatalf("rotate body = %s, err = %v", rec.Body.String(), err)
	}
	if until, err := time.Parse(time.RFC3339, rotated.WebhookSecretGraceUntil); err != nil || time.Until(until) < 23*time.Hour {
		t.Fatalf("grace_until = %q, err = %v, want about 24h out", rotated.WebhookSecretGraceUntil, err)
	}

	send := func(ref, secret string) int {
		body := pushBody(ref)
		rec := postGitWebhook(t, rt, "X-Hub-Signature-256", sign([]byte(secret), body), body, map[string]string{"X-GitHub-Event": "ping"})
		return rec.Code
	}
	if got := send("refs/heads/a", rotated.WebhookSecret); got != http.StatusOK {
		t.Fatalf("new secret = %d, want 200", got)
	}
	if got := send("refs/heads/b", oldSecret); got != http.StatusOK {
		t.Fatalf("old secret inside the window = %d, want 200", got)
	}
	rows, err := db.ListWebhookDeliveries(context.Background(), "web", 10, nil)
	if err != nil {
		t.Fatal(err)
	}
	noted := 0
	for _, row := range rows {
		if strings.Contains(row.Note, webhookNoteOldSecret) {
			noted++
		}
	}
	if noted != 1 {
		t.Fatalf("deliveries noting the old secret = %d, want 1", noted)
	}

	audits, err := db.ListAuditEntries(context.Background(), 50, nil, store.AuditEntryFilter{Action: auditActionWebhookOldSecret})
	if err != nil || len(audits) != 1 {
		t.Fatalf("old secret audit rows = %d, err = %v, want 1", len(audits), err)
	}

	for _, kv := range fake.values {
		if _, ok := kv[gitSourceOldSecretUntilKey]; ok {
			kv[gitSourceOldSecretUntilKey] = time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
		}
	}
	if got := send("refs/heads/c", oldSecret); got != http.StatusUnauthorized {
		t.Fatalf("old secret after the window = %d, want 401", got)
	}
	for _, kv := range fake.values {
		if _, ok := kv[gitSourceOldSecretKey]; ok {
			t.Fatal("expired old secret was not cleared on read")
		}
	}
	if got := send("refs/heads/d", rotated.WebhookSecret); got != http.StatusOK {
		t.Fatalf("new secret after expiry = %d, want 200", got)
	}
}

func TestGitWebhookSecretGraceLoweredAndRevoked(t *testing.T) {
	for _, tc := range []struct{ name, rotateBody string }{
		{"grace lowered", ""},
		{"revoke_old", `{"revoke_old":true}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeGitSourceSecrets()
			rt, db := newTestRouterWithGitSourceSecrets(t, deletableGitSourceSecrets{fake})
			cookie := loginTestSession(t, rt, db)
			seedApp(t, db, "web")
			oldSecret := connectGitSource(t, rt, cookie, `{"repo_url":"https://github.com/org/web.git"}`).WebhookSecret

			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/git-source/rotate-webhook-secret", tc.rotateBody))
			if rec.Code != http.StatusOK {
				t.Fatalf("rotate = %d %s", rec.Code, rec.Body.String())
			}
			if tc.rotateBody == "" {
				if _, err := rt.runtimeSettings.Set(context.Background(), runtimesettings.KeyWebhookSecretGrace, json.RawMessage(`"1s"`), "test"); err != nil {
					t.Fatal(err)
				}
			}
			body := pushBody("refs/heads/a")
			got := postGitWebhook(t, rt, "X-Hub-Signature-256", sign([]byte(oldSecret), body), body, map[string]string{"X-GitHub-Event": "ping"})
			if got.Code != http.StatusUnauthorized {
				t.Fatalf("old secret = %d, want 401", got.Code)
			}
		})
	}
}
