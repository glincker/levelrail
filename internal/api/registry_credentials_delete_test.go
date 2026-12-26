package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestHandleDeleteRegistryCredential_InUse(t *testing.T) {
	rt, db := newTestRouterWithRegistryCredentialSecrets(t, &fakeRegistryCredentialSecretsSetter{})
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveRegistryCredential(ctx, store.RegistryCredential{ID: "rc1", Name: "ghcr-bot", RegistryHost: "ghcr.io", Username: "bot", CreatedAt: "2026-08-17T00:00:00Z"}); err != nil {
		t.Fatalf("save credential: %v", err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "ghcr.io/a/b", RegistryCredentialID: "rc1"}); err != nil {
		t.Fatalf("save service: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/registry-credentials/rc1", ""))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "in use by web") {
		t.Fatalf("status = %d, body = %s, want 409 naming web", rec.Code, rec.Body.String())
	}
}
