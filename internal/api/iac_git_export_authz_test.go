package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/gitsshkey"
	"github.com/glincker/levelrail/internal/gitwriteback"
	"github.com/glincker/levelrail/internal/store"
)

// A team scoped caller must not use the shared GitHub App to read or write a
// repository that is not the app's own, vouched for source.
func TestAppIaCGitExportTeamScopedCallerStaysOnOwnSource(t *testing.T) {
	t.Parallel()
	const own = "https://github.com/acme/infra.git"
	for _, tc := range []struct {
		name, source, repo, token string
		appAuth                   bool
		want                      int
	}{
		{"no source", "", "acme/infra", "", false, http.StatusForbidden},
		{"another repository", own, "victim/site", "", true, http.StatusForbidden},
		{"source the team pointed there itself", own, "acme/infra", "", false, http.StatusForbidden},
		{"source an instance admin connected", own, "acme/infra", "", true, http.StatusCreated},
		{"source with its own token", own, "acme/infra", "app-own-token", false, http.StatusCreated},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			f := newTeamFixture(t)
			secrets, prov := newFakeGitSourceSecrets(), &fakeWriteProvider{}
			f.rt.gitSources, f.rt.gitSourceSecrets, f.rt.gitWriteback = f.db, secrets, fakeWriteConnector{p: prov}
			if tc.source != "" {
				if err := f.db.SaveGitSourceWithAppAuth(ctx, store.GitSource{ServiceName: appA, RepoURL: tc.source, Branch: "main"}, tc.appAuth); err != nil {
					t.Fatal(err)
				}
			}
			if tc.token != "" {
				if err := secrets.SetValue(ctx, store.GitSourceSecretsKey(appA), gitSourceTokenKey, tc.token); err != nil {
					t.Fatal(err)
				}
			}
			do := func(extra string) *httptest.ResponseRecorder {
				return serve(f.rt, authedRequest(t, f.cookies[store.TeamRoleOwner], http.MethodPost, "/api/v1/apps/"+appA+"/iac/export", `{"repo":"`+tc.repo+`","path":"missing.txt"`+extra+`}`))
			}
			rec := do(`,"open_pr":true`)
			if rec.Code != tc.want {
				t.Fatalf("export = %d %s, want %d", rec.Code, rec.Body.String(), tc.want)
			}
			if wrote := len(prov.commits)+len(prov.prs) > 0; wrote != (tc.want == http.StatusCreated) {
				t.Fatalf("commits=%d prs=%d", len(prov.commits), len(prov.prs))
			}
			if tc.want == http.StatusForbidden {
				if rec := do(`,"drift_only":true`); rec.Code != http.StatusForbidden {
					t.Fatalf("drift only = %d %s, want 403", rec.Code, rec.Body.String())
				}
			}
		})
	}
}

// The deploy key of another app never serves this app, even for the same repository.
func TestOwnSourceCredentialUsesOnlyTheAppsDeployKey(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	secrets := newFakeGitSourceSecrets()
	rt, db := newTestRouterWithGitSourceSecrets(t, secrets)
	for _, app := range []string{"mine", "other"} {
		if err := db.SaveGitSource(ctx, store.GitSource{ServiceName: app, RepoURL: "git@github.com:acme/infra.git", Branch: "main"}); err != nil {
			t.Fatal(err)
		}
	}
	pair, err := gitsshkey.Generate()
	if err != nil {
		t.Fatal(err)
	}
	for field, v := range map[string]string{gitsshkey.PrivateKeyField: string(pair.PrivatePEM), gitsshkey.HostKeyField: pair.PublicKey} {
		if err := secrets.SetValue(ctx, store.GitSourceSecretsKey("other"), field, v); err != nil {
			t.Fatal(err)
		}
	}
	r := httptest.NewRequest(http.MethodPost, "/", nil).WithContext(teamScopedCtx())
	repo := gitwriteback.Repo{Owner: "acme", Name: "infra"}
	if _, ok, err := rt.ownSourceCredential(r, "mine", repo, true); ok || err != nil {
		t.Fatalf("app without a key: ok=%v err=%v, want refused", ok, err)
	}
	if cred, ok, err := rt.ownSourceCredential(r, "other", repo, true); !ok || err != nil || cred.via != "deploy_key" {
		t.Fatalf("app with its own key: ok=%v err=%v via=%q", ok, err, cred.via)
	}
	if _, ok, _ := rt.ownSourceCredential(r, "other", gitwriteback.Repo{Owner: "acme", Name: "site"}, true); ok {
		t.Fatal("own key used for another repository")
	}
}
