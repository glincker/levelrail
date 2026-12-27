package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/store"
)

// racingGitHubAppClient runs onLookup while a caller is inside the GitHub call.
type racingGitHubAppClient struct {
	*fakeGitHubAppClient
	onLookup func()
}

func (c *racingGitHubAppClient) GetInstallation(context.Context, string, string, int64) (githubapp.InstallationInfo, error) {
	if c.onLookup != nil {
		c.onLookup()
	}
	return githubapp.InstallationInfo{AppID: 42, AccountLogin: "acme-corp", AccountType: "organization"}, nil
}

func TestGitHubAppInstallationWrites_Concurrent(t *testing.T) {
	ctx := context.Background()
	secrets := newFakeGitHubAppSecrets()
	client := &racingGitHubAppClient{fakeGitHubAppClient: &fakeGitHubAppClient{}}
	rt, db := newTestRouterWithGitHubApp(t, secrets, client)
	cookie := loginTestSession(t, rt, db)
	if err := secrets.SetValue(ctx, store.GitHubAppSecretsKey(), "private_key", testRSAPrivateKeyPEM(t)); err != nil {
		t.Fatalf("seed key: %v", err)
	}
	if err := db.SaveGitHubAppConnection(ctx, store.GitHubAppConnection{
		AppID: 42, ClientID: "Iv1.abc", InstanceURL: "https://github.com", CreatedAt: "2026-08-14T00:00:00Z",
	}); err != nil {
		t.Fatalf("seed connection: %v", err)
	}
	if err := db.UpsertGitHubAppInstallation(ctx, 111, "old-corp", "organization"); err != nil {
		t.Fatalf("seed installation: %v", err)
	}
	seeded, err := db.ListGitHubAppInstallations(ctx)
	if err != nil || len(seeded) != 1 {
		t.Fatalf("ListGitHubAppInstallations() = %+v, %v", seeded, err)
	}

	do := func(method, path, body string) int {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		return rec.Code
	}
	connect := func() int {
		return do(http.MethodPost, "/api/v1/github-app/installations", `{"installation_id":222}`)
	}

	requests := []*http.Request{
		authedRequest(t, cookie, http.MethodPost, "/api/v1/github-app/installations", `{"installation_id":222}`),
		authedRequest(t, cookie, http.MethodDelete, fmt.Sprintf("/api/v1/github-app/installations/%d", seeded[0].ID), ""),
	}
	handler := rt.Handler()
	codes := make([]int, len(requests))
	var wg sync.WaitGroup
	for i, req := range requests {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			codes[i] = rec.Code
		}()
	}
	wg.Wait()
	if codes[0] != http.StatusOK || codes[1] != http.StatusNoContent {
		t.Fatalf("connect, delete status = %v, want 200, 204", codes)
	}

	// The App is disconnected while connect is waiting on GitHub.
	client.onLookup = func() {
		if code := do(http.MethodDelete, "/api/v1/github-app", ""); code != http.StatusOK {
			t.Errorf("disconnect status = %d, want 200", code)
		}
	}
	if code := connect(); code != http.StatusConflict {
		t.Fatalf("connect status = %d, want 409", code)
	}
	left, err := db.ListGitHubAppInstallations(ctx)
	if err != nil || len(left) != 0 {
		t.Fatalf("ListGitHubAppInstallations() = %+v, %v, want empty", left, err)
	}
}
