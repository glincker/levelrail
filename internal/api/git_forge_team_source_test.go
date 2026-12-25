package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/bitbucketapp"
	"github.com/glincker/levelrail/internal/giteaapp"
	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/gitlabapp"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

// githubDeployCalls are the forge calls fakeGitHubAppClient has no method for.
type githubDeployCalls interface {
	CreateDeployment(ctx context.Context, instanceURL, token, owner, repo, ref, environment, description string, production bool) (int64, error)
	CreateDeploymentStatus(ctx context.Context, instanceURL, token, owner, repo string, id int64, state githubapp.DeploymentState, environmentURL, logURL, description string) error
	CompareChangedFiles(ctx context.Context, instanceURL, token, owner, repo, base, head string) ([]string, error)
	PullRequestFiles(ctx context.Context, instanceURL, token, owner, repo string, number int) ([]string, error)
}

type githubAppForgeFake struct {
	*fakeGitHubAppClient
	githubDeployCalls
}

func TestConnectedAccountsServeOnlyInstanceSources(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		provider, repoURL string
		preview           func(rt *Router, gs store.GitSource) bool
	}{
		{webhook.CommentProviderGitHub, appAuthRepoURL, func(rt *Router, gs store.GitSource) bool {
			_, _, _, _, ok := rt.previewGitHubTarget(ctx, "web", gs)
			return ok
		}},
		{gitProviderGitLab, "https://gitlab.example.com/org/web.git", func(rt *Router, gs store.GitSource) bool {
			_, _, _, ok := rt.previewGitLabTarget(ctx, "web", gs)
			return ok
		}},
		{gitProviderGitea, "https://git.example.com/org/web.git", func(rt *Router, gs store.GitSource) bool {
			_, _, _, ok := rt.previewGiteaTarget(ctx, "web", gs)
			return ok
		}},
		{gitProviderBitbucket, "https://bitbucket.org/org/web.git", func(rt *Router, gs store.GitSource) bool {
			_, _, ok := rt.previewBitbucketTarget(ctx, "web", gs)
			return ok
		}},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			var rt *Router
			if tc.provider == webhook.CommentProviderGitHub {
				rt = newAppAuthRouter(t)
				rt.githubAppClient = githubAppForgeFake{fakeGitHubAppClient: &fakeGitHubAppClient{mintToken: githubapp.InstallationToken{Token: "ghs"}}}
			} else {
				var db *store.DB
				rt, db = newGitConnTestRouter(t, authorizedConnSecrets(t, tc.provider))
				rt.gitlabAppClient, rt.giteaAppClient, rt.bitbucketAppClient = &gitlabapp.Client{}, &giteaapp.Client{}, &bitbucketapp.Client{}
				seedProviderConn(t, db, tc.provider, "https://"+store.RepoHost(tc.repoURL), "cid")
			}
			for _, appAuth := range []bool{true, false} {
				gs := store.GitSource{ServiceName: "web", RepoURL: tc.repoURL, PostPRComments: true, AppAuth: appAuth}
				if _, err := rt.resolveForge(ctx, &gs); (err == nil) != appAuth || (!appAuth && !errors.Is(err, errNoForge)) {
					t.Errorf("app_auth=%v: resolveForge err = %v", appAuth, err)
				}
				if ok := tc.preview(rt, gs); ok != appAuth {
					t.Errorf("app_auth=%v: preview target ok = %v", appAuth, ok)
				}
				if _, ok := rt.prCommandForgeFor(ctx, "web", gs, tc.provider); ok != appAuth {
					t.Errorf("app_auth=%v: comment command forge ok = %v", appAuth, ok)
				}
			}
		})
	}
}

func TestSourceHooksOnConnectionOnlyForInstanceSources(t *testing.T) {
	ctx := context.Background()
	const hookURL, path = "https://deploy.example.com/hook", "acme/web"
	fake := &gitlabHookFake{fakeGitLabAppClient: &fakeGitLabAppClient{
		projects: []gitlabapp.Project{{ID: 42, PathWithNamespace: path, HTTPURLToRepo: "https://gitlab.example.com/acme/web.git"}},
	}}
	rt, db := newTestRouterWithGitLabAndGitSource(t, authorizedGitLabSecrets(t), fake, newFakeGitSourceSecrets())
	conn := seedGitLabAppConnection(t, db)
	for _, connID := range []string{"", conn.ID} {
		team := store.GitSource{ServiceName: "web", RepoURL: "https://gitlab.example.com/acme/web.git", ConnectionID: connID}
		admin := team
		admin.AppAuth = true

		if _, err := rt.webhookTargetFor(ctx, gitProviderGitLab, team, path); !errors.Is(err, errWebhookNoProvider) {
			t.Errorf("connection %q: target err = %v", connID, err)
		}
		if err := rt.createGitSourceHook(ctx, team, "gitlab.example.com", path, hookURL, "s"); !errors.Is(err, errWebhookNoProvider) || len(fake.hooks) != 0 {
			t.Errorf("connection %q: create err = %v, hooks = %v", connID, err, fake.hooks)
		}
		if err := rt.createGitSourceHook(ctx, admin, "gitlab.example.com", path, hookURL, "s"); err != nil {
			t.Fatal(err)
		}
		if err := rt.removeGitSourceHook(ctx, team, hookURL); err != nil || !slices.Equal(fake.hooks, []string{hookURL}) {
			t.Errorf("connection %q: remove err = %v, hooks = %v", connID, err, fake.hooks)
		}
		if err := rt.removeGitSourceHook(ctx, admin, hookURL); err != nil || len(fake.hooks) != 0 {
			t.Fatalf("connection %q: admin remove err = %v, hooks = %v", connID, err, fake.hooks)
		}
	}
}

func TestSourceHooksOnGitHubAppOnlyForInstanceSources(t *testing.T) {
	ctx := context.Background()
	const hookURL = "https://deploy.example.com/hook"
	rt, fake, _ := movingSetup(t)
	team := store.GitSource{ServiceName: "web", RepoURL: "https://github.com/acme/web.git"}
	admin := team
	admin.AppAuth = true

	if err := rt.createGitSourceHook(ctx, team, "github.com", "acme/web", hookURL, "s"); !errors.Is(err, errWebhookNoProvider) || fake.createHookCount != 0 {
		t.Fatalf("create err = %v, creates = %d", err, fake.createHookCount)
	}
	if err := rt.createGitSourceHook(ctx, admin, "github.com", "acme/web", hookURL, "s"); err != nil || len(fake.hooks) != 1 {
		t.Fatalf("admin create err = %v, hooks = %d", err, len(fake.hooks))
	}
	if err := rt.removeGitSourceHook(ctx, team, hookURL); err != nil || len(fake.hooks) != 1 {
		t.Fatalf("remove err = %v, hooks = %d", err, len(fake.hooks))
	}
}

func TestAnalysisTokenUsesConnectionsOnlyForInstanceCallers(t *testing.T) {
	rt, db := newGitConnTestRouter(t, authorizedGitLabSecrets(t))
	seedGitLabAppConnection(t, db)
	const repoURL = "https://gitlab.example.com/org/web.git"
	req := authedRequest(t, loginTestSession(t, rt, db), http.MethodPost, "/api/v1/imports/analyze", "")
	for _, c := range []struct {
		name string
		ctx  context.Context
		want string
	}{
		{"instance caller", instanceScopedCtx(), "at-1"},
		{"team caller", teamScopedCtx(), ""},
	} {
		if got := rt.analysisToken(req.WithContext(c.ctx), repoURL); got != c.want {
			t.Errorf("%s: token = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestIaCDriftCheckSkipsTeamSources(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	rt.gitSources, rt.gitWriteback = db, fakeWriteConnector{p: &fakeWriteProvider{}}
	for app, appAuth := range map[string]bool{"admin-app": true, "team-app": false} {
		seedApp(t, db, app)
		if err := db.SaveGitSourceWithAppAuth(ctx, store.GitSource{ServiceName: app, RepoURL: "https://github.com/a/b.git", Branch: "main"}, appAuth); err != nil {
			t.Fatal(err)
		}
		if err := db.SetIaCExportTarget(ctx, store.IaCExportTarget{App: app, Repo: "a/b", Path: "missing.txt"}); err != nil {
			t.Fatal(err)
		}
	}
	rt.CheckIaCDrift(ctx)
	targets, err := db.ListIaCExportTargets(ctx)
	if err != nil || len(targets) != 2 {
		t.Fatalf("targets = %+v, err = %v", targets, err)
	}
	for _, target := range targets {
		if checked := target.State != ""; checked != (target.App == "admin-app") {
			t.Errorf("%s: state = %q", target.App, target.State)
		}
	}
}
