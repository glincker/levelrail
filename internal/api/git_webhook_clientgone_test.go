package api

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
)

type ctxRecordingBuilder struct {
	*sequencedBuilder
	ctxErrs []error
}

func (b *ctxRecordingBuilder) Deploy(ctx context.Context, req deploy.Request, progress func(build.ProgressEvent)) (string, error) {
	b.ctxErrs = append(b.ctxErrs, ctx.Err())
	return b.sequencedBuilder.Deploy(ctx, req, progress)
}

// sendThenHangUp delivers a webhook whose client disconnects while the source is being fetched.
func sendThenHangUp(t *testing.T, rt *Router, secret, event string, body []byte) {
	t.Helper()
	reqCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dir := t.TempDir()
	rt.gitSourceFetch = func(ctx context.Context, _, _, _ string) (string, func(), error) {
		cancel()
		return dir, func() {}, ctx.Err()
	}
	req := httptest.NewRequestWithContext(reqCtx, http.MethodPost, "/api/v1/webhooks/github/web", bytes.NewReader(body))
	req.Header.Set("X-GitHub-Event", event)
	req.Header.Set("X-Hub-Signature-256", sign([]byte(secret), body))
	rt.Handler().ServeHTTP(httptest.NewRecorder(), req)
}

func requireLiveBuildAndDelivery(t *testing.T, db *store.DB, b *ctxRecordingBuilder) {
	t.Helper()
	if len(b.ctxErrs) != 1 || b.ctxErrs[0] != nil {
		t.Fatalf("build context errors = %v, want one build on a live context", b.ctxErrs)
	}
	rows, err := db.ListWebhookDeliveries(context.Background(), "web", 10, nil)
	if err != nil || len(rows) != 1 || rows[0].StatusCode >= http.StatusBadRequest {
		t.Fatalf("deliveries = %+v, err = %v, want one successful row", rows, err)
	}
}

func TestWebhookClientGone(t *testing.T) {
	t.Run("pull request", func(t *testing.T) {
		rt, db, secret, builder := setUpPreviewApp(t)
		rec := &ctxRecordingBuilder{sequencedBuilder: builder}
		rt.builder = rec
		sendThenHangUp(t, rt, secret, "pull_request", githubPullRequestBody("opened", 42, "sha1", "main"))
		requireLiveBuildAndDelivery(t, db, rec)
		p, err := db.GetPreviewEnvironmentByAppAndPR(context.Background(), "web", 42)
		if err != nil || p.Status != store.PreviewStatusActive {
			t.Fatalf("preview = %+v, err = %v, want active", p, err)
		}
	})
	t.Run("branch", func(t *testing.T) {
		rt, db, secret, builder := setUpPreviewApp(t)
		setBranchDeployPolicy(t, rt, db, `{"mode":"patterns","patterns":["dev"]}`)
		rec := &ctxRecordingBuilder{sequencedBuilder: builder}
		rt.builder = rec
		sendThenHangUp(t, rt, secret, "push", []byte(`{"ref":"refs/heads/dev","after":"sha-a","before":"base1","repository":{"full_name":"org/web"}}`))
		requireLiveBuildAndDelivery(t, db, rec)
	})
	t.Run("release", func(t *testing.T) {
		rt, db := newTestRouterWithGitSourceSecrets(t, newFakeGitSourceSecrets())
		cookie := loginTestSession(t, rt, db)
		seedApp(t, db, "web")
		created := connectGitSource(t, rt, cookie, `{"repo_url":"https://github.com/org/web.git","branch":"main","trigger_mode":"release"}`)
		rec := &ctxRecordingBuilder{sequencedBuilder: &sequencedBuilder{db: db, tag: "web:v1"}}
		rt.builder = rec
		sendThenHangUp(t, rt, created.WebhookSecret, "release", []byte(`{"action":"published","release":{"tag_name":"v1.0.0"}}`))
		requireLiveBuildAndDelivery(t, db, rec)
	})
}
