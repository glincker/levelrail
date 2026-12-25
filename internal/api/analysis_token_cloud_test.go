package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/repolayout"
)

func TestAnalysisToken_ConnectionsAreInstanceOnly(t *testing.T) {
	secrets := newFakeGitConnSecrets()
	rt, db := newGitConnTestRouter(t, secrets)
	req := authedRequest(t, loginTestSession(t, rt, db), http.MethodPost, "/api/v1/imports/analyze", "")
	seedGitConn(t, db, secrets, gitProviderAzureDevOps, "dev.azure.com", "az", true)
	seedGitConn(t, db, secrets, gitProviderBitbucket, "bitbucket.org", "bb", true)
	seedGitConn(t, db, secrets, gitProviderForgejo, "forge.example.com", "fj", true)

	cases := []struct{ repo, want string }{
		{"https://dev.azure.com/acme/Shop/_git/app", "at-az"},
		{"https://bitbucket.org/acme/app", "at-bb"},
		{"https://forge.example.com/acme/app", "at-fj"},
		{"http://dev.azure.com/acme/Shop/_git/app", ""},
		{"http://bitbucket.org/acme/app", ""},
		{"https://evil.example/acme/Shop/_git/app", ""},
	}
	for _, c := range cases {
		if got := rt.analysisToken(req, c.repo); got != c.want {
			t.Errorf("analysisToken(%s) = %q, want %q", c.repo, got, c.want)
		}
		if got := rt.analysisToken(req.WithContext(teamScopedCtx()), c.repo); got != "" {
			t.Errorf("team scoped analysisToken(%s) = %q, want none", c.repo, got)
		}
	}
}

func TestAnalysisToken_SelfHostedStaysUnderItsAddress(t *testing.T) {
	for _, provider := range []string{gitProviderGitLab, gitProviderGitea, gitProviderForgejo, gitProviderBitbucketServer} {
		t.Run(provider, func(t *testing.T) {
			secrets := newFakeGitConnSecrets()
			rt, db := newGitConnTestRouter(t, secrets)
			req := authedRequest(t, loginTestSession(t, rt, db), http.MethodPost, "/api/v1/imports/analyze", "")
			seedGitConn(t, db, secrets, provider, "code.example.com/git", "sh", true)
			for repo, want := range map[string]string{
				"https://code.example.com/git/acme/app":      "at-sh",
				"http://code.example.com/git/acme/app":       "",
				"https://code.example.com/other/acme/app":    "",
				"https://code.example.com/git-evil/acme/app": "",
				"https://code.example.com:8443/git/acme/app": "",
			} {
				if got := rt.analysisToken(req, repo); got != want {
					t.Errorf("analysisToken(%s) = %q, want %q", repo, got, want)
				}
			}
		})
	}
}

func TestRepoUnderInstanceScheme(t *testing.T) {
	const plain, secure = "http://code.lan:3000/git", "https://code.lan:3000/git"
	cases := []struct {
		repo, instance string
		want           bool
	}{
		{"http://code.lan:3000/git/acme/app", plain, true},
		{"http://code.lan:3000/other/acme/app", plain, false},
		{"http://code.lan/git/acme/app", plain, false},
		{"http://code.lan:3000/git/acme/app", secure, false},
		{"https://code.lan:3000/git/acme/app", secure, true},
	}
	for _, c := range cases {
		if got := repoUnderInstanceScheme(c.repo, c.instance); got != c.want {
			t.Errorf("repoUnderInstanceScheme(%q, %q) = %v, want %v", c.repo, c.instance, got, c.want)
		}
	}
}

func TestAnalysisRoutes_ConnectedTokenNeedsReadSensitive(t *testing.T) {
	secrets := newFakeGitConnSecrets()
	rt, db := newGitConnTestRouter(t, secrets)
	seedGitConn(t, db, secrets, gitProviderForgejo, "forge.example.com", "fj", true)
	const repo = "https://forge.example.com/acme/app"
	var got []string
	rt.repoLayoutSource = func(_ context.Context, _, _, token string, _ repolayout.Hosts) (repolayout.Source, error) {
		got = append(got, token)
		return &fakeLayoutSource{files: map[string]string{"package.json": `{"name":"a"}`}}, nil
	}
	callers := []struct{ bearer, want string }{
		{seedMatrixToken(t, db, "wr", []string{AbilityRead, AbilityWrite}), ""},
		{seedMatrixToken(t, db, "rs", []string{AbilityRead, AbilityWrite, AbilityReadSensitive}), "at-fj"},
	}
	for _, c := range callers {
		request := func(path string) *http.Request {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(`{"repo_url":"`+repo+`","ref":"main","branch":"main"}`))
			req.Header.Set("Authorization", "Bearer "+c.bearer)
			return req
		}
		for _, path := range []string{"/api/v1/imports/analyze", "/api/v1/apps/repo-plan", "/api/v1/imports/repo/plan"} {
			got = nil
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, request(path))
			if rec.Code != http.StatusOK || len(got) != 1 || got[0] != c.want {
				t.Errorf("%s: status = %d, tokens = %q, want one %q", path, rec.Code, got, c.want)
			}
		}
		if tok := rt.previewToken(request("/api/v1/git-sources/preview"), repo, ""); tok != c.want {
			t.Errorf("preview without an account: token = %q, want %q", tok, c.want)
		}
	}
}

func TestPlanConnectionToken_StaysInItsOrganization(t *testing.T) {
	secrets := newFakeGitConnSecrets()
	rt, db := newGitConnTestRouter(t, secrets)
	c := seedGitConn(t, db, secrets, gitProviderAzureDevOps, "dev.azure.com/acme", "az", true)
	for repo, want := range map[string]string{
		"https://dev.azure.com/acme/Shop/_git/app":  "at-az",
		"https://dev.azure.com/other/Shop/_git/app": "",
	} {
		if got := rt.planConnectionToken(t.Context(), repo, c.ID); got != want {
			t.Errorf("planConnectionToken(%s) = %q, want %q", repo, got, want)
		}
	}
}
