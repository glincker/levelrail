package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// A push that lands after the reviewer listed the preview must not ride on their approval.
func TestForkPreview_PushBeforeApprovalRefusesReviewedCommit(t *testing.T) {
	rt, db, secret, builder := setUpPreviewApp(t)
	cookie := loginTestSession(t, rt, db)
	sendPullRequestWebhook(rt, secret, githubPullRequestBodyFrom("opened", 42, "sha1", "main", "mallory/web"))
	sendPullRequestWebhook(rt, secret, githubPullRequestBodyFrom("synchronize", 42, "sha2", "main", "mallory/web"))

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/previews/42/approve", `{"confirm":true,"head_sha":"sha1","share_secrets":true}`))
	rt.previewDeploys.Wait()
	if rec.Code != http.StatusConflict || len(builder.calls) != 0 {
		t.Fatalf("status = %d, builds = %d, want 409 and no build", rec.Code, len(builder.calls))
	}
}
