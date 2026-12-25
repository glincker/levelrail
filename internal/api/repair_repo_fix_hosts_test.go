package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/bitbucketapp"
	"github.com/glincker/levelrail/internal/store"
)

// A connected account writes only for an instance level source and caller, and only to its own
// Azure DevOps organization, although every organization shares one host.
func TestRepoFixConnectionStaysWithItsOwner(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	secrets, own := newFakeGitConnSecrets(), newFakeGitSourceSecrets()
	rt, db := newGitConnTestRouter(t, secrets, WithGitSourceSecrets(own))
	seedBoundTestToken(t, db, "tok_high", "plain-high", AbilityRead, AbilityWriteSensitive)
	seedApp(t, db, "web")
	bitbucket := seedGitConn(t, db, secrets, gitProviderBitbucket, "bitbucket.org", "bee", true)
	azure := seedGitConn(t, db, secrets, gitProviderAzureDevOps, "dev.azure.com/acme", "ann", true)
	const bitbucketRepo, azureRepo = "https://bitbucket.org/acme/web.git", "https://dev.azure.com/acme/Shop/_git/web"

	for _, tc := range []struct {
		name, repoURL, connection string
		appAuth, team             bool
		wantTarget, wantToken     string
	}{
		{"bitbucket", bitbucketRepo, bitbucket.ID, true, false, "bitbucket acme/web", "at-bee"},
		{"bitbucket not selected", bitbucketRepo, "", true, false, "bitbucket acme/web", ""},
		{"bitbucket team source", bitbucketRepo, bitbucket.ID, false, false, "bitbucket acme/web", ""},
		{"bitbucket team caller", bitbucketRepo, bitbucket.ID, true, true, "bitbucket acme/web", ""},
		{"account of another host", bitbucketRepo, azure.ID, true, false, "bitbucket acme/web", ""},
		{"azure", azureRepo, azure.ID, true, false, "azure_devops Shop/web", "at-ann"},
		{"azure other organization", "https://dev.azure.com/other/Shop/_git/web", azure.ID, true, false, "azure_devops Shop/web", ""},
	} {
		gs := store.GitSource{ServiceName: "web", RepoURL: tc.repoURL, Branch: "main", BuildType: "railpack", AppAuth: tc.appAuth, ConnectionID: tc.connection}
		if err := db.SaveGitSourceWithAppAuth(ctx, gs, gs.AppAuth); err != nil {
			t.Fatal(err)
		}
		if err := db.SetGitSourceConnection(ctx, "web", gs.ConnectionID); err != nil {
			t.Fatal(err)
		}
		target, ok, err := rt.repoFixTargetOf(ctx, gs)
		if got := target.provider + " " + target.repo.Owner + "/" + target.repo.Name; err != nil || !ok || got != tc.wantTarget {
			t.Errorf("%s: target %q %v %v", tc.name, got, ok, err)
			continue
		}
		req := bearerRequest(http.MethodPost, "/", "", "plain-high")
		if tc.team {
			req = req.WithContext(teamScopedCtx())
		}
		cred, ok, err := rt.repoFixCredential(req, gs, target, true)
		if err != nil || ok != (tc.wantToken != "") || cred.tok != tc.wantToken {
			t.Errorf("%s: token %q %v %v, want %q", tc.name, cred.tok, ok, err, tc.wantToken)
		}
	}

	// The app's own access token needs no connected account.
	if err := own.SetValue(ctx, store.GitSourceSecretsKey("web"), gitSourceTokenKey, "app-own-token"); err != nil {
		t.Fatal(err)
	}
	gs := store.GitSource{ServiceName: "web", RepoURL: "https://dev.azure.com/other/Shop/_git/web", AppAuth: true}
	target, _, err := rt.repoFixTargetOf(ctx, gs)
	if err != nil || target.instance != "https://dev.azure.com/other" {
		t.Fatalf("target: %+v %v", target, err)
	}
	if cred, ok, err := rt.repoFixCredential(bearerRequest(http.MethodPost, "/", "", "plain-high"), gs, target, true); err != nil || !ok || cred.via != "app_token" {
		t.Fatalf("own token: %q %v %v", cred.via, ok, err)
	}
}

// Settings write back on Bitbucket: one commit on a new branch, then its pull request.
func TestGitWritebackOnBitbucket(t *testing.T) {
	t.Parallel()
	const repo, sha = "/repositories/acme/web", "0123456789abcdef0123456789abcdef01234567"
	committed := false
	var pull map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer at-1" {
			t.Errorf("credential on %s: %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		switch p := strings.TrimPrefix(r.URL.Path, repo); {
		case r.Method == http.MethodPost && p == "/src":
			committed = true
			w.WriteHeader(http.StatusCreated)
		case r.Method == http.MethodPost && p == "/pullrequests":
			raw, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(raw, &pull); err != nil {
				t.Errorf("decode pull request: %v", err)
			}
			githubJSON(w, http.StatusCreated, `{"id":4}`)
		case p == "":
			githubJSON(w, http.StatusOK, `{"mainbranch":{"name":"main"}}`)
		case p == "/refs/branches/main", committed && p == "/refs/branches/levelrail/x":
			githubJSON(w, http.StatusOK, `{"target":{"hash":"`+sha+`"}}`)
		default:
			githubJSON(w, http.StatusNotFound, `{}`)
		}
	}))
	t.Cleanup(srv.Close)
	rt, db := newGitConnTestRouter(t, authorizedBitbucketSecrets(t))
	rt.bitbucketAppClient = &bitbucketapp.Client{HTTP: srv.Client(), APIBaseURL: srv.URL}
	seedBitbucketAppConnection(t, db)
	cookie := loginTestSession(t, rt, db)

	rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/git/repos/acme/web/commits?provider=bitbucket",
		`{"branch":"levelrail/x","message":"m","open_pr":true,"changes":[{"path":"a.md","content":"x"}]}`))
	var got gitCommitResponse
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &got) != nil {
		t.Fatalf("commit: %d %s", rec.Code, rec.Body.String())
	}
	if got.CommitSHA != sha || got.PullRequest == nil || got.PullRequest.URL != "https://bitbucket.org/acme/web/pull-requests/4" || pull["title"] != "m" {
		t.Fatalf("result: %+v, pull request %v", got, pull)
	}
}
