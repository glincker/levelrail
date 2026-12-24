package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// TestDeployPreviewEnvironment_DomainConflict_PartialSuccess is the
// "domain assignment fails" half-succeeded case: a base domain is
// configured, so the preview requests one, but the domain is already
// claimed elsewhere. The preview must still come up, just without that
// domain, and the API must report it as a 207 with a StatusReason, not
// a hard 500.
func TestDeployPreviewEnvironment_DomainConflict_PartialSuccess(t *testing.T) {
	rt, db, secret, builder := setUpPreviewApp(t)
	ctx := context.Background()

	settings, err := db.GetIngressSettings(ctx)
	if err != nil {
		t.Fatalf("GetIngressSettings() error = %v", err)
	}
	settings.PrimaryDomain = "example.com"
	if err := db.UpdateIngressSettings(ctx, settings); err != nil {
		t.Fatalf("UpdateIngressSettings() error = %v", err)
	}

	builder.errs = []error{&store.ErrDomainTaken{Domain: "pr-42.web.example.com", Owner: "someone-else"}}

	body := githubPullRequestBody("opened", 42, "sha1", "main")
	rec := sendPullRequestWebhook(rt, secret, body)
	if rec.Code != http.StatusMultiStatus {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusMultiStatus, rec.Body.String())
	}

	if len(builder.calls) != 2 {
		t.Fatalf("Deploy called %d times, want 2 (initial attempt + no-domain retry)", len(builder.calls))
	}
	if len(builder.calls[0].Service.Domains) == 0 {
		t.Errorf("first Deploy call had no domain, want the requested preview domain")
	}
	if len(builder.calls[1].Service.Domains) != 0 {
		t.Errorf("retry Deploy call had domains %v, want none", builder.calls[1].Service.Domains)
	}

	preview, err := db.GetPreviewEnvironmentByAppAndPR(ctx, "web", 42)
	if err != nil {
		t.Fatalf("GetPreviewEnvironmentByAppAndPR() error = %v", err)
	}
	if preview.Status != store.PreviewStatusActive {
		t.Errorf("Status = %q, want %q (still usable, just domain-less)", preview.Status, store.PreviewStatusActive)
	}
	if preview.Domain != "" {
		t.Errorf("Domain = %q, want empty after a collision", preview.Domain)
	}
	if preview.StatusReason == "" {
		t.Errorf("StatusReason is empty, want an explanation of the domain collision")
	}

	if _, err := db.GetDesiredService(ctx, "web-pr-42"); err != nil {
		t.Fatalf("preview service was not created despite the domain conflict: %v", err)
	}
}

// TestTeardownPreviewApp_PartialFailure is the "teardown partially
// fails" half-succeeded case: one of two fanned-out services refuses to
// delete. The preview_environments row must survive (not be deleted) so
// the manual teardown action has something to retry, and the API must
// report 207, not a silent 200 or a full 500.
func TestTeardownPreviewApp_PartialFailure(t *testing.T) {
	secrets := newFakeGitSourceSecrets()
	rt, db := newTestRouterWithGitSourceSecrets(t, secrets)
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")

	created := connectGitSource(t, rt, cookie, `{
		"repo_url":"https://github.com/org/web.git",
		"branch":"main",
		"services": {"web": {"build": {"type": "dockerfile"}, "port": 3000}, "worker": {"build": {"type": "dockerfile"}}}
	}`)
	setPreviewEnabled(t, rt, cookie)

	builder := &sequencedBuilder{db: db, tag: "levelrail/web-pr-42:sha1"}
	rt.builder = builder
	rt.gitSourceFetch = newFakeGitSourceFetch(&[]fakeGitSourceFetchCall{}, t.TempDir(), new(bool), nil)

	opened := githubPullRequestBody("opened", 42, "sha1", "main")
	if rec := sendPullRequestWebhook(rt, created.WebhookSecret, opened); rec.Code != http.StatusOK {
		t.Fatalf("opened: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if _, err := db.GetDesiredService(context.Background(), "web-pr-42-web"); err != nil {
		t.Fatalf("fanned-out preview service not created: %v", err)
	}
	if _, err := db.GetDesiredService(context.Background(), "web-pr-42-worker"); err != nil {
		t.Fatalf("fanned-out preview service not created: %v", err)
	}

	rt.apps = &failingDeleteAppStore{AppStore: db, failName: "web-pr-42-worker"}

	closed := githubPullRequestBody("closed", 42, "sha1", "main")
	rec := sendPullRequestWebhook(rt, created.WebhookSecret, closed)
	if rec.Code != http.StatusMultiStatus {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusMultiStatus, rec.Body.String())
	}

	preview, err := db.GetPreviewEnvironmentByAppAndPR(context.Background(), "web", 42)
	if err != nil {
		t.Fatalf("GetPreviewEnvironmentByAppAndPR() error = %v, want the row to survive a partial teardown", err)
	}
	if preview.Status != store.PreviewStatusRemoving {
		t.Errorf("Status = %q, want %q", preview.Status, store.PreviewStatusRemoving)
	}
	if preview.StatusReason == "" {
		t.Errorf("StatusReason is empty, want an explanation naming the undeleted service")
	}
	if _, err := db.GetDesiredService(context.Background(), "web-pr-42-web"); !errors.Is(err, store.ErrServiceNotFound) {
		t.Errorf("web-pr-42-web GetDesiredService() error = %v, want ErrServiceNotFound (it should have deleted fine)", err)
	}
	if _, err := db.GetDesiredService(context.Background(), "web-pr-42-worker"); err != nil {
		t.Errorf("web-pr-42-worker GetDesiredService() error = %v, want the service to still exist after its own delete failed", err)
	}

	// Retrying with the failure lifted (the manual teardown action's own
	// real-world use case) must finish the job.
	rt.apps = db
	rec = rt.teardownAndRecord(t, "web", 42)
	if rec.Code != http.StatusOK {
		t.Fatalf("retry teardown: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if _, err := db.GetPreviewEnvironmentByAppAndPR(context.Background(), "web", 42); !errors.Is(err, store.ErrPreviewEnvironmentNotFound) {
		t.Errorf("GetPreviewEnvironmentByAppAndPR() after retry error = %v, want ErrPreviewEnvironmentNotFound", err)
	}
}

// teardownAndRecord drives POST .../previews/{number}/teardown directly
// (the manual teardown action), reusing whatever cookie-less router
// state the caller already set up: the webhook path already exercises
// closed-event teardown, so this helper covers the HTTP-handler path
// specifically.
func (rt *Router) teardownAndRecord(t *testing.T, appName string, prNumber int) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/apps/%s/previews/%d/teardown", appName, prNumber), nil)
	req.SetPathValue("name", appName)
	req.SetPathValue("number", fmt.Sprintf("%d", prNumber))
	rt.handleTeardownPreviewEnvironment(rec, req)
	return rec
}

func TestHandleListPreviewEnvironments(t *testing.T) {
	rt, db, secret, _ := setUpPreviewApp(t)

	body := githubPullRequestBody("opened", 42, "sha1", "main")
	if rec := sendPullRequestWebhook(rt, secret, body); rec.Code != http.StatusOK {
		t.Fatalf("opened: status = %d, body = %s", rec.Code, rec.Body.String())
	}

	cookie := loginTestSession(t, rt, db)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/previews", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}

	var got []previewEnvironmentResource
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("len(got) = %d, want 1", len(got))
	}
	if got[0].PRNumber != 42 {
		t.Errorf("PRNumber = %d, want 42", got[0].PRNumber)
	}
}

// A failed read must not look like a preview without databases: removal deletes them.
func TestHandleListPreviewEnvironments_DatabasesUnknown(t *testing.T) {
	for _, table := range []string{"preview_ephemeral_databases", "preview_database_isolations"} {
		t.Run(table, func(t *testing.T) {
			rt, db, secret, _ := setUpPreviewApp(t)
			if rec := sendPullRequestWebhook(rt, secret, githubPullRequestBody("opened", 42, "sha1", "main")); rec.Code != http.StatusOK {
				t.Fatalf("opened: status = %d, body = %s", rec.Code, rec.Body.String())
			}
			cookie := loginTestSession(t, rt, db)
			unknown := func() bool {
				rec := httptest.NewRecorder()
				rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/previews", ""))
				var got []previewEnvironmentResource
				if err := json.NewDecoder(rec.Body).Decode(&got); err != nil || len(got) != 1 {
					t.Fatalf("previews = %+v (%v)", got, err)
				}
				return got[0].DatabasesUnknown
			}
			if unknown() {
				t.Fatal("databases_unknown is set although the read worked")
			}
			if _, err := db.ExecContext(context.Background(), "DROP TABLE "+table); err != nil {
				t.Fatal(err)
			}
			if !unknown() {
				t.Fatal("databases_unknown is not set after a failed read")
			}
		})
	}
}

func TestHandleListPreviewEnvironments_Empty(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/previews", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if body := rec.Body.String(); body != "[]" && body != "[]\n" {
		t.Errorf("body = %q, want an empty JSON array", body)
	}
}

func TestHandleSetPreviewEnabled_NoGitSource(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/preview-settings", `{"enabled":true}`))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

// TestHandleSetPreviewEnabled_MissingBothFields guards
// setPreviewSettingsRequest's own "at least one of enabled/
// post_pr_comments" requirement: an empty body would otherwise be a
// silent no-op that still returns 200.
func TestHandleSetPreviewEnabled_MissingBothFields(t *testing.T) {
	secrets := newFakeGitSourceSecrets()
	rt, db := newTestRouterWithGitSourceSecrets(t, secrets)
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	connectGitSource(t, rt, cookie, `{"repo_url":"https://github.com/org/web.git","branch":"main"}`)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/preview-settings", `{}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
}

// TestHandleSetPreviewEnabled_PostPRCommentsIndependentOfEnabled proves
// the two toggles never clobber each other: enabling post_pr_comments
// alone must leave enabled at whatever it already was, and vice versa
// (setPreviewSettingsRequest's own doc comment).
func TestHandleSetPreviewEnabled_PostPRCommentsIndependentOfEnabled(t *testing.T) {
	secrets := newFakeGitSourceSecrets()
	rt, db := newTestRouterWithGitSourceSecrets(t, secrets)
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	connectGitSource(t, rt, cookie, `{"repo_url":"https://github.com/org/web.git","branch":"main"}`)

	setPreviewEnabled(t, rt, cookie)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/preview-settings", `{"post_pr_comments":true}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("set post_pr_comments: status = %d, body = %s", rec.Code, rec.Body.String())
	}

	var got previewSettingsResource
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !got.Enabled {
		t.Error("Enabled = false, want true (untouched by a post_pr_comments-only request)")
	}
	if !got.PostPRComments {
		t.Errorf("PostPRComments = false, want true")
	}

	gs, err := db.GetGitSource(context.Background(), "web")
	if err != nil {
		t.Fatalf("GetGitSource() error = %v", err)
	}
	if !gs.PreviewEnabled || !gs.PostPRComments {
		t.Errorf("GetGitSource() = %+v, want both PreviewEnabled and PostPRComments true", gs)
	}
}

// TestHandleTeardownPreviewEnvironment_ResponseIsPlainText guards the fix
// for the same reflected-XSS pattern CodeQL flagged in
// handleGitPushWebhook: this response's message embeds
// preview.PreviewAppID, built from a webhook-sourced PR number, so it
// must never be served without an explicit non-HTML content type.
func TestHandleTeardownPreviewEnvironment_ResponseIsPlainText(t *testing.T) {
	rt, _, secret, _ := setUpPreviewApp(t)

	body := githubPullRequestBody("opened", 42, "sha1", "main")
	if rec := sendPullRequestWebhook(rt, secret, body); rec.Code != http.StatusOK {
		t.Fatalf("opened: status = %d, body = %s", rec.Code, rec.Body.String())
	}

	rec := rt.teardownAndRecord(t, "web", 42)
	if rec.Code != http.StatusOK {
		t.Fatalf("teardown: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Errorf("Content-Type = %q, want %q", ct, "text/plain; charset=utf-8")
	}
}

func TestHandleTeardownPreviewEnvironment_NotFound(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/previews/1/teardown", ""))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestHandleListPreviewEnvironments_GatedFlag(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedAppWithDomains(t, db, "pr-1.example.com", "pr-2.example.com", "pr-3.example.com")
	ctx := context.Background()
	for i, domain := range []string{"pr-1.example.com", "pr-2.example.com", "pr-3.example.com"} {
		if err := db.SavePreviewEnvironment(ctx, store.PreviewEnvironment{
			ID: fmt.Sprintf("pv%d", i), AppName: "web", PRNumber: i + 1, PreviewAppID: fmt.Sprintf("web-pr-%d", i+1),
			Domain: domain, Status: store.PreviewStatusActive, CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z",
		}); err != nil {
			t.Fatalf("SavePreviewEnvironment() error = %v", err)
		}
	}
	if err := db.SetDomainAuthGate(ctx, store.DomainAuthGate{Domain: "pr-1.example.com", Enabled: true, Provider: store.GateProviderBuiltin, CheckPath: "/"}); err != nil {
		t.Fatalf("SetDomainAuthGate() error = %v", err)
	}

	if err := db.SetDomainBasicAuth(ctx, "pr-3.example.com", "operator"); err != nil {
		t.Fatalf("SetDomainBasicAuth() error = %v", err)
	}

	list := func(req *http.Request) map[int]bool {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		var got []previewEnvironmentResource
		if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
			t.Fatalf("decode: %v", err)
		}
		out := map[int]bool{}
		for _, p := range got {
			out[p.PRNumber] = p.Gated != nil && *p.Gated
		}
		return out
	}
	if got := list(authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/previews", "")); !got[1] || got[2] || !got[3] {
		t.Errorf("gated = %v, want PRs 1 and 3 gated, PR 2 open", got)
	}

	const plaintext = "viewer-token" //nolint:gosec // fake fixture
	if err := db.SaveAPIToken(ctx, store.APIToken{
		ID: "tok_viewer", Name: "viewer", TokenHash: hashToken(plaintext), Abilities: []string{AbilityRead}, CreatedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	if got := list(bearerRequest(http.MethodGet, "/api/v1/apps/web/previews", "", plaintext)); !got[1] || got[2] || !got[3] {
		t.Errorf("viewer gated = %v, want PRs 1 and 3 gated, PR 2 open", got)
	}
}
