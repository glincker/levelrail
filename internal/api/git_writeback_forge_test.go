package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/giteaapp"
	"github.com/glincker/levelrail/internal/store"
)

func TestGitWritebackForgeSelection(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	rt.gitWriteback = fakeWriteConnector{p: &fakeWriteProvider{}}
	cookie := loginTestSession(t, rt, db)

	for _, tc := range []struct {
		name, target string
		want         int
	}{
		{"github stays the default", "/api/v1/git/repos/a/b/tree?provider=github", http.StatusOK},
		{"unknown provider", "/api/v1/git/repos/a/b/tree?provider=svn", http.StatusBadRequest},
		{"no connected account never falls back", "/api/v1/git/repos/a/b/tree?provider=gitlab", http.StatusConflict},
		{"unknown account", "/api/v1/git/repos/a/b/tree?provider=gitea&connection=nope", http.StatusNotFound},
		{"nested owner outside gitlab", "/api/v1/git/repos/a%2Fc/b/tree?provider=gitea", http.StatusBadRequest},
		{"bitbucket without an account", "/api/v1/git/repos/a/b/tree?provider=bitbucket", http.StatusConflict},
		{"azure without an account", "/api/v1/git/repos/a/b/tree?provider=azure_devops", http.StatusConflict},
		{"nested azure project", "/api/v1/git/repos/a%2Fc/b/tree?provider=azure_devops", http.StatusBadRequest},
		{"dot segment", "/api/v1/git/repos/a%2F%2E%2E/b/tree?provider=gitlab", http.StatusBadRequest},
	} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, tc.target, ""))
		if rec.Code != tc.want {
			t.Errorf("%s: got %d %s", tc.name, rec.Code, rec.Body.String())
		}
	}
}

func TestHeldRequestPathShowsProviderAndAccount(t *testing.T) {
	t.Parallel()
	const commits, export = "POST /api/v1/git/repos/{owner}/{repo}/commits", "POST /api/v1/apps/{name}/iac/export"
	for _, tc := range []struct{ name, pattern, path, query, want string }{
		{"github", commits, "/api/v1/git/repos/a/b/commits", "", "/api/v1/git/repos/a/b/commits?provider=github"},
		{"default account", commits, "/api/v1/git/repos/a/b/commits", "provider=gitlab", "/api/v1/git/repos/a/b/commits?connection=default&provider=gitlab"},
		{"only allowed keys", commits, "/api/v1/git/repos/a/b/commits", "provider=gitea&connection=gc_1&token=hidden", "/api/v1/git/repos/a/b/commits?connection=gc_1&provider=gitea"},
		{"path cannot pose as query", commits, "/api/v1/git/repos/a?provider=github/b/commits", "provider=gitlab", "/api/v1/git/repos/a%3Fprovider=github/b/commits?connection=default&provider=gitlab"},
		{"export ignores the query", export, "/api/v1/apps/web/iac/export", "provider=gitlab", "/api/v1/apps/web/iac/export?provider=github"},
		{"other requests", "POST /api/v1/apps/{name}/deploys", "/api/v1/apps/web/deploys", "provider=gitlab", "/api/v1/apps/web/deploys"},
	} {
		r := httptest.NewRequest(http.MethodPost, "/?"+tc.query, nil)
		if got := heldRequestPath(agentRequest{Pattern: tc.pattern, Path: tc.path}, r); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

// Every write-back audit row names the provider and the account that was
// resolved, also when the request left the account out.
func TestGitWritebackAuditNamesResolvedConnection(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/pulls"):
			githubJSON(w, http.StatusCreated, `{"number":3}`)
		case r.Method == http.MethodPost:
			githubJSON(w, http.StatusCreated, `{"commit":{"sha":"abc"}}`)
		case strings.HasSuffix(r.URL.Path, "/repos/a/b"):
			githubJSON(w, http.StatusOK, `{"default_branch":"main"}`)
		default:
			githubJSON(w, http.StatusNotFound, `{}`)
		}
	}))
	t.Cleanup(srv.Close)
	rt, db := newGitConnTestRouter(t, authorizedGiteaSecrets(t))
	rt.giteaAppClient = &giteaapp.Client{HTTP: srv.Client()}
	conn := seedProviderConn(t, db, gitProviderGitea, srv.URL, "cid")
	cookie := loginTestSession(t, rt, db)

	for _, tc := range []struct {
		action, route, body string
		want                int
	}{
		{"git.commit", "commits", `{"message":"m","changes":[{"path":"a.md","content":"x"}]}`, http.StatusCreated},
		{"git.commit.refused", "commits", `{"branch":"main","message":"m","changes":[{"path":"a.md","content":"x"}]}`, http.StatusUnprocessableEntity},
		{"git.pr.open", "pulls", `{"head":"levelrail/x","base":"main","title":"t"}`, http.StatusCreated},
	} {
		rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/git/repos/a/b/"+tc.route+"?provider=gitea", tc.body))
		if rec.Code != tc.want {
			t.Fatalf("%s: got %d %s", tc.action, rec.Code, rec.Body.String())
		}
	}
	entries, err := db.ListAuditEntries(context.Background(), 100, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	details := map[string]string{}
	for _, e := range entries {
		details[e.Action] = e.Detail
	}
	for _, action := range []string{"git.commit", "git.commit.refused", "git.pr.open"} {
		var d struct{ Provider, Connection string }
		if err := json.Unmarshal([]byte(details[action]), &d); err != nil || d.Provider != gitProviderGitea || d.Connection != conn.ID {
			t.Errorf("%s detail = %q (%v)", action, details[action], err)
		}
	}
}
