package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestPreviewCloseFiltered(t *testing.T) {
	rt, db, secret, builder := setUpPreviewApp(t)
	requireStatusOK(t, sendPullRequestWebhook(rt, secret, githubPullRequestBody("opened", 42, "sha1", "main")))

	cookie := loginTestSession(t, rt, db)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/preview-policy", `{"target_branches":["release/*"]}`))
	requireStatusOK(t, rec)

	requireStatusOK(t, sendPullRequestWebhook(rt, secret, githubPullRequestBody("synchronize", 42, "sha2", "main")))
	requireStatusOK(t, sendPullRequestWebhook(rt, secret, githubPullRequestBody("opened", 43, "sha3", "main")))
	if len(builder.calls) != 1 {
		t.Fatalf("builds = %d, want filtered open and update to build nothing", len(builder.calls))
	}

	requireStatusOK(t, sendPullRequestWebhook(rt, secret, githubPullRequestBody("closed", 42, "sha2", "main")))
	if _, err := db.GetPreviewEnvironmentByAppAndPR(context.Background(), "web", 42); !errors.Is(err, store.ErrPreviewEnvironmentNotFound) {
		t.Fatalf("preview lookup after close: error = %v, want not found", err)
	}

	rec = sendPullRequestWebhook(rt, secret, githubPullRequestBody("closed", 43, "sha3", "main"))
	requireStatusOK(t, rec)
	if !strings.HasPrefix(rec.Body.String(), "ignored:") {
		t.Fatalf("close without a preview: body = %q, want ignored", rec.Body.String())
	}
}
