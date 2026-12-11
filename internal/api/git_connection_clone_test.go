package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/giteaapp"
	"github.com/glincker/levelrail/internal/sourcecache"
	"github.com/glincker/levelrail/internal/store"
)

func TestCloneCredential_FromGitConnection(t *testing.T) {
	ctx := context.Background()
	secrets := newFakeGitConnSecrets()
	gitea := &fakeGiteaAppClient{refreshTokens: giteaapp.Tokens{AccessToken: "at-fresh", RefreshToken: "rt-fresh", ExpiresAt: time.Now().Add(time.Hour)}}
	rt, db := newGitConnTestRouter(t, secrets)
	rt.giteaAppClient = gitea
	rt.gitSources = db
	conn := seedGitConn(t, db, secrets, gitProviderForgejo, "forge.example.com", "acme", true)

	const repo = "https://forge.example.com/acme/web.git"
	save := func(name, url, connID string) {
		t.Helper()
		if err := db.SaveGitSource(ctx, store.GitSource{ServiceName: name, RepoURL: url, Branch: "main"}); err != nil {
			t.Fatal(err)
		}
		if connID != "" {
			if err := db.SetGitSourceConnection(ctx, name, connID); err != nil {
				t.Fatal(err)
			}
		}
	}
	save("web", repo, conn.ID)
	save("pasted", repo, "")
	save("elsewhere", "https://evil.example.net/acme/web.git", conn.ID)
	save("cleartext", "http://forge.example.com/acme/web.git", conn.ID)
	save("otherport", "https://forge.example.com:8443/acme/web.git", conn.ID)

	cases := []struct{ name, url, want string }{
		{"web", repo, "at-acme"},
		{"web", "https://forge.example.com/acme/other.git", ""},
		{"pasted", repo, ""},
		{"elsewhere", "https://evil.example.net/acme/web.git", ""},
		{"cleartext", "http://forge.example.com/acme/web.git", ""},
		{"otherport", "https://forge.example.com:8443/acme/web.git", ""},
	}
	for _, c := range cases {
		if got, _ := rt.cloneCredential(ctx, c.name, c.url, false); got != c.want {
			t.Errorf("cloneCredential(%s, %s) = %q, want %q", c.name, c.url, got, c.want)
		}
	}

	if got, _ := rt.cloneCredential(teamScopedCtx(), "web", repo, false); got != "" {
		t.Errorf("team scoped request got %q, want no token", got)
	}
	save("team", repo, conn.ID)
	if err := db.SetGitSourceAppAuth(ctx, "team", false); err != nil {
		t.Fatal(err)
	}
	if got, _ := rt.cloneCredential(ctx, "team", repo, false); got != "" {
		t.Errorf("team source outside a request got %q, want no token", got)
	}

	mustSetGitConnSecret(t, secrets, conn.SecretsKey, gitConnTokenExpiresKey, "1")
	if got, _ := rt.cloneCredential(ctx, "web", repo, false); got != "at-fresh" {
		t.Errorf("expired OAuth token: got %q, want the refreshed one", got)
	}
}

func TestTokenUsername(t *testing.T) {
	if got := sourcecache.TokenUsername("https://bitbucket.org/a/b.git"); got != "x-token-auth" {
		t.Errorf("bitbucket user = %q", got)
	}
	if got := sourcecache.TokenUsername("https://forge.example.com/a/b.git"); got != "x-access-token" {
		t.Errorf("default user = %q", got)
	}
}

func TestGitConnectionAttach_TeamScopedIsForbidden(t *testing.T) {
	rt, db := newTestRouterWithGitSourceSecrets(t, newFakeGitSourceSecrets())
	seedApp(t, db, "web")
	post := func(body string) *http.Request {
		return httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)).WithContext(teamScopedCtx())
	}

	rec := httptest.NewRecorder()
	rt.handleUseGitConnectionRepoAsSource(rec, post(`{"app_name":"web","repo":"7"}`))
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), gitConnAdminOnly) {
		t.Errorf("use-as-source = %d %s, want 403", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	rt.planStaticGit(rec, post(""), "web", &createStaticSiteGit{RepoURL: "https://forge.example.com/a/b.git", AccountID: "c1"})
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), gitConnAdminOnly) {
		t.Errorf("static site = %d %s, want 403", rec.Code, rec.Body.String())
	}
}
