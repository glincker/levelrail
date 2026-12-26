package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/azuredevops"
	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/store"
)

// fakeAzurePullRequests answers with pr, which stands for what the API reports now.
type fakeAzurePullRequests struct {
	AzureDevOpsClient
	*fakeAzureStatus
	pr         azuredevops.PullRequest
	getErr     error
	gets       int
	creates    int
	createErr  error
	prComments fakePRComments
}

func (f *fakeAzurePullRequests) GetPullRequest(context.Context, string, string, string, int) (azuredevops.PullRequest, error) {
	f.gets++
	return f.pr, f.getErr
}

func (f *fakeAzurePullRequests) ListPullRequestComments(context.Context, string, string, string, int) ([]gitprovider.Comment, error) {
	return f.prComments.list()
}

func (f *fakeAzurePullRequests) CreatePullRequestComment(_ context.Context, _, _, _ string, _ int, body string) (int64, error) {
	f.creates++
	if f.createErr != nil {
		return 0, f.createErr
	}
	return f.prComments.create(body), nil
}

func (f *fakeAzurePullRequests) UpdatePullRequestComment(_ context.Context, _, _, _ string, _ int, threadID int64, body string) error {
	return f.prComments.update(threadID, body)
}

func azurePullRequestBody(event, status string) []byte {
	b, _ := json.Marshal(map[string]any{
		"eventType": event,
		"resource": map[string]any{
			"pullRequestId": 42, "status": status,
			"sourceRefName": "refs/heads/feature-x", "targetRefName": "refs/heads/main",
			"lastMergeSourceCommit": map[string]any{"commitId": "sha1"},
			"repository":            map[string]any{"name": "app", "project": map[string]any{"name": "Shop"}},
		},
	})
	return b
}

func sendAzureWebhook(rt *Router, secret string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github/web", bytes.NewReader(body))
	req.SetBasicAuth(azuredevops.WebhookUser, secret)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	return rec
}

func setUpPreviewAppWithAzure(t *testing.T) (rt *Router, db *store.DB, secret string, f *fakeAzurePullRequests) {
	t.Helper()
	rt, db = newTestRouterWithProviderAndGitSource(t, authorizedConnSecrets(t, gitProviderAzureDevOps), newFakeGitSourceSecrets())
	f = &fakeAzurePullRequests{
		AzureDevOpsClient: rt.azureDevOpsClient, fakeAzureStatus: &fakeAzureStatus{},
		pr: azuredevops.PullRequest{ID: 42, Status: "active", HeadRef: "feature-x", HeadSHA: "sha1", BaseRef: "main", Repo: "Shop/app", HeadRepo: "Shop/app"},
	}
	rt.azureDevOpsClient = f
	cookie := loginTestSession(t, rt, db)
	seedProviderConn(t, db, gitProviderAzureDevOps, "https://dev.azure.com/acme", "")
	seedApp(t, db, "web")
	created := connectGitSource(t, rt, cookie, `{"repo_url":"https://dev.azure.com/acme/Shop/_git/app","branch":"main"}`)
	setPreviewEnabled(t, rt, cookie)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/preview-settings", `{"post_pr_comments":true}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("set post_pr_comments: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	rt.builder = &sequencedBuilder{db: db, tag: "levelrail/web-pr-42:sha1"}
	rt.gitSourceFetch = newFakeGitSourceFetch(&[]fakeGitSourceFetchCall{}, t.TempDir(), new(bool), nil)
	return rt, db, created.WebhookSecret, f
}

func azurePreview(t *testing.T, db *store.DB) *store.PreviewEnvironment {
	t.Helper()
	p, err := db.GetPreviewEnvironmentByAppAndPR(t.Context(), "web", 42)
	if errors.Is(err, store.ErrPreviewEnvironmentNotFound) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAzurePullRequest_DeploysAndReports(t *testing.T) {
	rt, db, secret, f := setUpPreviewAppWithAzure(t)
	if rec := sendAzureWebhook(rt, secret, azurePullRequestBody("git.pullrequest.created", "active")); rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if p := azurePreview(t, db); p == nil || p.Status != store.PreviewStatusActive || p.IsFork {
		t.Fatalf("preview = %+v, want active and not a fork", p)
	}
	if len(f.commit) != 2 || f.commit[0].State != azuredevops.StatusPending || f.commit[1].State != azuredevops.StatusSucceeded || f.commit[1].Context != previewStatusContext {
		t.Fatalf("commit statuses = %+v", f.commit)
	}
	if len(f.prComments.comments) != 1 {
		t.Fatalf("comments = %+v, want one", f.prComments.comments)
	}
	sendAzureWebhook(rt, secret, azurePullRequestBody("git.pullrequest.updated", "completed"))
	if p := azurePreview(t, db); p != nil {
		t.Fatalf("preview still there after completion: %+v", p)
	}
}

func TestAzurePullRequest_Refusals(t *testing.T) {
	created := azurePullRequestBody("git.pullrequest.created", "active")
	for _, tc := range []struct {
		name     string
		body     []byte
		setup    func(t *testing.T, db *store.DB, f *fakeAzurePullRequests)
		secret   string
		code     int
		status   string
		gets     int
		comments int
		// pending counts the "waiting for approval" statuses, the only kind a refusal may post.
		pending int
	}{
		{name: "wrong secret", body: created, secret: "nope", code: http.StatusUnauthorized},
		{name: "fork named by the API only", body: created, code: http.StatusOK, status: store.PreviewStatusAwaitingApproval, gets: 1, comments: 1, pending: 1,
			setup: func(_ *testing.T, _ *store.DB, f *fakeAzurePullRequests) { f.pr.HeadRepo = "Mallory/app" }},
		{name: "fork whose repository is gone", body: created, code: http.StatusOK, status: store.PreviewStatusAwaitingApproval, gets: 1, comments: 1, pending: 1,
			setup: func(_ *testing.T, _ *store.DB, f *fakeAzurePullRequests) { f.pr.HeadRepo = "" }},
		{name: "team scoped source never uses the connection", body: created, code: http.StatusOK, status: store.PreviewStatusAwaitingApproval,
			setup: func(t *testing.T, db *store.DB, _ *fakeAzurePullRequests) {
				if err := db.SetGitSourceAppAuth(t.Context(), "web", false); err != nil {
					t.Fatal(err)
				}
			}},
		{name: "lookup failed", body: created, code: http.StatusBadGateway, gets: 1,
			setup: func(_ *testing.T, _ *store.DB, f *fakeAzurePullRequests) { f.getErr = errors.New("boom") }},
		{name: "already closed on the host", body: created, code: http.StatusOK, gets: 1,
			setup: func(_ *testing.T, _ *store.DB, f *fakeAzurePullRequests) { f.pr.Status = "abandoned" }},
		{name: "another repository", body: bytes.Replace(created, []byte(`"Shop"`), []byte(`"Other"`), 1), code: http.StatusOK},
		{name: "no status", body: azurePullRequestBody("git.pullrequest.updated", ""), code: http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, secret, f := setUpPreviewAppWithAzure(t)
			if tc.setup != nil {
				tc.setup(t, db, f)
			}
			if tc.secret != "" {
				secret = tc.secret
			}
			if rec := sendAzureWebhook(rt, secret, tc.body); rec.Code != tc.code {
				t.Fatalf("status = %d, want %d, body = %s", rec.Code, tc.code, rec.Body.String())
			}
			got := ""
			if p := azurePreview(t, db); p != nil {
				got = p.Status
			}
			if got != tc.status || f.gets != tc.gets || len(f.prComments.comments) != tc.comments || len(f.commit) != tc.pending {
				t.Fatalf("preview = %q, lookups = %d, comments = %d, statuses = %+v", got, f.gets, len(f.prComments.comments), f.commit)
			}
			for _, s := range f.commit {
				if s.State != azuredevops.StatusPending || s.Description != previewStatusAwaitingApprovalText || s.TargetURL != "" {
					t.Errorf("status = %+v, want pending approval with no link", s)
				}
			}
			if b, ok := rt.builder.(*sequencedBuilder); !ok || len(b.calls) != 0 {
				t.Errorf("a refused pull request was built: %+v", rt.builder)
			}
			for _, c := range f.commit {
				if c.State != azuredevops.StatusPending {
					t.Fatalf("held fork status = %+v, want pending", c)
				}
			}
		})
	}
}

func TestAzurePullRequest_DeliveryLogNamesProvider(t *testing.T) {
	rt, db, secret, _ := setUpPreviewAppWithAzure(t)
	sendAzureWebhook(rt, secret, azurePullRequestBody("git.pullrequest.created", "active"))
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/apps/web/webhook-deliveries", ""))
	if body := rec.Body.String(); !strings.Contains(body, `"azure_devops"`) || !strings.Contains(body, `"git.pullrequest.created"`) {
		t.Fatalf("deliveries = %s", body)
	}
}

type brokenConnSecrets struct{ GitConnSecrets }

func (brokenConnSecrets) Exists(context.Context, string, string) (bool, error) {
	return false, errors.New("secrets unavailable")
}

type brokenConnStore struct{ GitConnectionsStore }

func (brokenConnStore) ListGitConnections(context.Context, string) ([]store.GitConnection, error) {
	return nil, errors.New("database is locked")
}

func TestAzurePullRequest_KeepsPreviewWhenItCannotVerify(t *testing.T) {
	updated := azurePullRequestBody("git.pullrequest.updated", "active")
	for _, tc := range []struct {
		name  string
		ctx   context.Context
		code  int
		broke func(rt *Router)
	}{
		{"token failure", context.Background(), http.StatusBadGateway, func(rt *Router) { rt.gitConnSecrets = brokenConnSecrets{rt.gitConnSecrets} }},
		{"connection store failure", context.Background(), http.StatusBadGateway, func(rt *Router) { rt.gitConns = brokenConnStore{rt.gitConns} }},
		{"team scoped caller", teamScopedCtx(), http.StatusForbidden, func(*Router) {}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, secret, f := setUpPreviewAppWithAzure(t)
			sendAzureWebhook(rt, secret, azurePullRequestBody("git.pullrequest.created", "active"))
			gs, err := db.GetGitSource(t.Context(), "web")
			if err != nil {
				t.Fatal(err)
			}
			tc.broke(rt)
			if code, msg := rt.processAzurePullRequest(tc.ctx, "web", *gs, updated); code != tc.code {
				t.Fatalf("status = %d, want %d, message = %s", code, tc.code, msg)
			}
			if p := azurePreview(t, db); p == nil || p.Status != store.PreviewStatusActive || f.gets != 1 {
				t.Fatalf("preview = %+v, lookups = %d, want the running preview untouched", p, f.gets)
			}
		})
	}
}
