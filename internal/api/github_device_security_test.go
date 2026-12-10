package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/store"
)

func signInRouter(t *testing.T, h http.HandlerFunc) (*Router, *store.DB, GitConnSecrets) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	secrets := newFakeGitConnSecrets()
	rt, db := newGitConnTestRouter(t, secrets, WithGitSourceSecrets(newFakeGitSourceSecrets()))
	rt.githubUser = &githubapp.Client{BaseURL: srv.URL, WebURL: srv.URL, HTTP: srv.Client()}
	return rt, db, secrets
}

func githubJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

func TestPreviewToken_ConnectionNeedsAbilityScopeAndHost(t *testing.T) {
	secrets := newFakeGitConnSecrets()
	rt, db := newGitConnTestRouter(t, secrets)
	cookie := loginTestSession(t, rt, db)
	c := seedGitConn(t, db, secrets, gitProviderGitLab, "gitlab.example.com", "octo", true)
	const repo = "https://gitlab.example.com/a/b"
	req := authedRequest(t, cookie, http.MethodPost, "/api/v1/git-sources/preview", "")

	if rt.previewToken(req, repo, c.ID) == "" {
		t.Fatal("an admin must get the connection token on its own host")
	}
	if rt.previewToken(req, "https://evil.example.com/a/b", c.ID) != "" {
		t.Fatal("token released for another host")
	}
	if rt.previewToken(req.WithContext(teamScopedCtx()), repo, c.ID) != "" {
		t.Fatal("token released to a team caller")
	}
	if rt.previewToken(httptest.NewRequest(http.MethodPost, "/", nil), repo, c.ID) != "" {
		t.Fatal("token released without read:sensitive")
	}
}

func TestGitHubConnection_BranchesAndAccessRefuseTeamCallers(t *testing.T) {
	secrets := newFakeGitConnSecrets()
	rt, db := newGitConnTestRouter(t, secrets)
	c := seedGitConn(t, db, secrets, gitProviderGitHub, githubDeviceHost, "octo", true)
	for name, h := range map[string]http.HandlerFunc{
		"branches": rt.handleListGitConnectionBranches, "access": rt.handleGetGitConnectionAccess,
	} {
		req := httptest.NewRequest(http.MethodGet, "/?repo=octo/web", nil).WithContext(teamScopedCtx())
		req.SetPathValue("id", c.ID)
		rec := httptest.NewRecorder()
		h(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s: status = %d, want 403", name, rec.Code)
		}
	}
}

func TestGitHubDeviceForge_OnlyRecordedInstanceSources(t *testing.T) {
	secrets := newFakeGitConnSecrets()
	rt, db := newGitConnTestRouter(t, secrets)
	c := seedGitConn(t, db, secrets, gitProviderGitHub, githubDeviceHost, "octo", true)
	gs := store.GitSource{RepoURL: "https://github.com/octo/web.git", ConnectionID: c.ID, AppAuth: true}
	if _, ok := rt.githubDeviceForge(context.Background(), &gs); !ok {
		t.Fatal("the recorded connection must be used")
	}
	team, unrecorded := gs, gs
	team.AppAuth, unrecorded.ConnectionID = false, ""
	for name, src := range map[string]store.GitSource{"team source": team, "host match": unrecorded} {
		if _, ok := rt.githubDeviceForge(context.Background(), &src); ok {
			t.Errorf("%s: signed in token must not be used", name)
		}
	}
}

func TestGitHubDeviceConnection_OnePerAccount(t *testing.T) {
	rt, db, _ := signInRouter(t, func(w http.ResponseWriter, _ *http.Request) {
		githubJSON(w, 200, `{"id":42,"login":"octo"}`)
	})
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := rt.saveGitHubDeviceConnection(t.Context(), githubDeviceFlow{clientID: "Iv1.shared"}, githubapp.UserToken{AccessToken: "ghu_a"}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	conns, err := db.ListGitConnections(t.Context(), gitProviderGitHub)
	if err != nil || len(conns) != 1 {
		t.Fatalf("connections = %d, err %v, want 1", len(conns), err)
	}
}

func TestGitHubConnectPoll_RetriesSaveWithoutAskingForTheTokenAgain(t *testing.T) {
	var mu sync.Mutex
	tokenCalls, userCalls := 0, 0
	rt, db, _ := signInRouter(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == "/login/oauth/access_token" {
			tokenCalls++
			githubJSON(w, 200, `{"access_token":"ghu_access","expires_in":28800}`)
			return
		}
		userCalls++
		if userCalls == 1 {
			githubJSON(w, 500, `{"message":"boom"}`)
			return
		}
		githubJSON(w, 200, `{"id":42,"login":"octo"}`)
	})
	cookie := loginTestSession(t, rt, db)
	rt.githubDeviceFlows.add("f1", githubDeviceFlow{clientID: "Iv1.shared", deviceCode: "d", expires: time.Now().Add(time.Minute), lifetime: time.Minute}, time.Now())

	// The user lookup is retried inside one save, so poll until it lands.
	var body string
	for range 3 {
		body = gcRequest(t, rt, cookie, http.MethodPost, "/api/v1/github-connect/poll", `{"flow_id":"f1"}`).Body.String()
		if strings.Contains(body, githubConnectConnected) {
			break
		}
	}
	if !strings.Contains(body, githubConnectConnected) || tokenCalls != 1 {
		t.Fatalf("poll = %s, token calls = %d", body, tokenCalls)
	}
}

func TestGitHubSignInRefreshFailureNeedsReauthorize(t *testing.T) {
	rt, db, secrets := signInRouter(t, func(w http.ResponseWriter, _ *http.Request) {
		githubJSON(w, 200, `{"error":"incorrect_client_credentials"}`)
	})
	c := seedGitConn(t, db, secrets, gitProviderGitHub, githubDeviceHost, "octo", true)
	if err := rt.saveGitTokens(t.Context(), c, gitOAuthTokens{Access: "ghu_old", Refresh: "ghr_old", Expires: time.Now().Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := rt.gitConnToken(t.Context(), c.ID); err == nil {
		t.Fatal("refresh must fail")
	}
	if got := rt.gitConnHealth(t.Context(), c.ID); got.Status != store.GitConnNeedsReauthorize {
		t.Fatalf("status = %q", got.Status)
	}
}
