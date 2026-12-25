package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/gitlabapp"
	"github.com/glincker/levelrail/internal/repofix"
	"github.com/glincker/levelrail/internal/store"
)

// A failed build of a GitLab app gets its fix as a merge request, with the account the app selected.
func TestRepoFixOnGitLab(t *testing.T) {
	t.Parallel()
	const project = "/api/v4/projects/grp%2Fsub%2Fweb"
	content := base64.StdEncoding.EncodeToString([]byte("{\n  \"name\": \"web\"\n}\n"))
	var commit, mergeRequest map[string]any
	tokens := map[string]bool{}
	cloneOnly := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokens[r.Header.Get("Authorization")] = true
		p := strings.TrimPrefix(r.URL.EscapedPath(), project)
		read := func(into *map[string]any) {
			raw, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(raw, into); err != nil {
				t.Errorf("decode %s: %v", p, err)
			}
		}
		switch {
		case cloneOnly:
			githubJSON(w, http.StatusForbidden, `{}`)
		case r.Method == http.MethodPost && p == "/repository/commits":
			read(&commit)
			githubJSON(w, http.StatusCreated, `{"id":"c1"}`)
		case r.Method == http.MethodPost && p == "/merge_requests":
			read(&mergeRequest)
			githubJSON(w, http.StatusCreated, `{"iid":9,"web_url":"https://git.test/mr/9"}`)
		case p == "":
			githubJSON(w, http.StatusOK, `{"default_branch":"main"}`)
		case p == "/repository/commits/main":
			githubJSON(w, http.StatusOK, `{"id":"base1"}`)
		case p == "/repository/tree":
			githubJSON(w, http.StatusOK, `[{"id":"b1","type":"blob","path":"package.json"}]`)
		case p == "/repository/files/package.json":
			githubJSON(w, http.StatusOK, `{"blob_id":"b1","content":"`+content+`"}`)
		default:
			githubJSON(w, http.StatusNotFound, `{}`)
		}
	}))
	t.Cleanup(srv.Close)

	ctx := context.Background()
	rt, db := newGitConnTestRouter(t, authorizedGitLabSecrets(t))
	rt.gitlabAppClient = &gitlabapp.Client{HTTP: srv.Client()}
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	conn := seedProviderConn(t, db, gitProviderGitLab, srv.URL, "cid")
	source := func(repoURL, connection string) {
		t.Helper()
		if err := db.SaveGitSource(ctx, store.GitSource{ServiceName: "web", RepoURL: repoURL, Branch: "main", BuildType: "railpack"}); err != nil {
			t.Fatal(err)
		}
		if err := db.SetGitSourceConnection(ctx, "web", connection); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Now().Add(-time.Minute)
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "dep_bad", ServiceName: "web", Image: "web:1", Source: store.DeployAttemptSourceImage, Status: store.DeployAttemptStatusRunning, StartedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishDeployAttempt(ctx, "dep_bad", store.DeployAttemptStatusFailed, at.Add(time.Second), buildStepErrorMarker+"\nThe engine \"node\" is incompatible with this module. Expected version \">=22\""); err != nil {
		t.Fatal(err)
	}
	preview := func() repoFixResource {
		t.Helper()
		rec := serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/repo-fix?deploy_id=dep_bad", ""))
		var out repoFixResource
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("preview: %d %s", rec.Code, rec.Body.String())
		}
		return out
	}

	source("https://git.example.net/acme/web.git", "")
	if got := preview(); got.Reason != repoFixUnsupported {
		t.Fatalf("unsupported host: %+v", got)
	}
	// The host is known through the connection, but the app did not select it.
	source(srv.URL+"/grp/sub/web.git", "")
	if got := preview(); got.Reason != repoFixNoCredential || len(tokens) != 0 {
		t.Fatalf("connection borrowed: %+v, tokens %v", got, tokens)
	}
	source(srv.URL+"/grp/sub/web.git", conn.ID)
	cloneOnly = true
	if got := preview(); got.Reason != repoFixNoCredential {
		t.Fatalf("token without access: %+v", got)
	}
	cloneOnly = false

	got := preview()
	if len(got.Fixes) != 1 || got.Provider != gitProviderGitLab || got.Repo != "grp/sub/web" || commit != nil {
		t.Fatalf("preview: %+v, commit %v", got, commit)
	}
	rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/repo-fix/pull-request",
		`{"deploy_id":"dep_bad","code":"`+repofix.CodeNodeVersion+`","digest":"`+got.Fixes[0].Digest+`"}`))
	var opened repoFixOpenResource
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &opened) != nil || opened.PullRequest.Number != 9 || opened.Provider != gitProviderGitLab {
		t.Fatalf("open: %d %s", rec.Code, rec.Body.String())
	}
	branch, _ := commit["branch"].(string)
	if commit["start_sha"] != "base1" || !strings.HasPrefix(branch, "levelrail/fix-node-version-") {
		t.Fatalf("commit: %v", commit)
	}
	if mergeRequest["source_branch"] != branch || mergeRequest["target_branch"] != "main" {
		t.Fatalf("merge request: %v", mergeRequest)
	}
	if len(tokens) != 1 || !tokens["Bearer at-1"] {
		t.Fatalf("tokens used: %v", tokens)
	}
}

func TestForgeRepoFromURL(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, provider, instance, repo, want string }{
		{"nested group", gitProviderGitLab, "https://git.test", "https://git.test/a/b/c.git", "a/b c"},
		{"instance below a path", gitProviderGitLab, "https://git.test/gitlab/", "https://git.test/gitlab/a/web", "a web"},
		{"outside that path", gitProviderGitLab, "https://git.test/gitlab", "https://git.test/other/web", ""},
		{"gitea has no groups", gitProviderGitea, "https://git.test", "https://git.test/a/b/c", ""},
		{"dot segment", gitProviderGitLab, "https://git.test", "https://git.test/a/%2e%2e/web", ""},
		{"no owner", gitProviderForgejo, "https://git.test", "https://git.test/web", ""},
		{"cleartext instance", gitProviderGitea, "http://git.test:3000", "https://git.test:3000/a/web", ""},
		{"bitbucket cloud", gitProviderBitbucket, "https://bitbucket.org", "https://bitbucket.org/a/web.git", "a web"},
		{"azure project", gitProviderAzureDevOps, "https://dev.azure.com/acme", "https://dev.azure.com/acme/My%20Shop/_git/app", "My Shop app"},
		{"azure other organization", gitProviderAzureDevOps, "https://dev.azure.com/acme", "https://dev.azure.com/other/Shop/_git/app", ""},
		{"azure dot segment", gitProviderAzureDevOps, "https://dev.azure.com/acme", "https://dev.azure.com/acme/%2e%2e/_git/app", ""},
		{"no write back", gitProviderBitbucketServer, "https://git.test", "https://git.test/a/web", ""},
	} {
		repo, ok := forgeRepoFromURL(tc.repo, store.GitConnection{Provider: tc.provider, InstanceURL: tc.instance})
		if got := strings.TrimSpace(repo.Owner + " " + repo.Name); got != tc.want || ok != (tc.want != "") {
			t.Errorf("%s: got %q %v, want %q", tc.name, got, ok, tc.want)
		}
	}
}
