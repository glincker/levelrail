package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
)

// mountRefusingBuilder refuses one service's deploy for gained host mounts and passes the rest through.
type mountRefusingBuilder struct {
	*fakeBuilder
	refused string
}

func (b mountRefusingBuilder) Deploy(ctx context.Context, req deploy.Request, progress func(build.ProgressEvent)) (string, error) {
	if req.ServiceName == b.refused {
		return "", deploy.ErrGainedMounts
	}
	return b.fakeBuilder.Deploy(ctx, req, progress)
}

func TestGitPushWebhookNamesRefusedMountDeploy(t *testing.T) {
	cases := []struct {
		name, refused string
		wantStatus    int
	}{
		{"single service", "web", http.StatusConflict},
		{"additional service", "worker", http.StatusMultiStatus},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rt, db := newTestRouterWithGitSourceSecrets(t, newFakeGitSourceSecrets())
			cookie := loginTestSession(t, rt, db)
			seedApp(t, db, "web")
			seedApp(t, db, "worker")
			created := connectGitSource(t, rt, cookie, `{"repo_url":"https://github.com/org/web.git","branch":"main","build_type":"dockerfile",
				"additional_services":{"worker":{"build_type":"dockerfile"}}}`)
			rt.gitSourceFetch = newFakeGitSourceFetch(&[]fakeGitSourceFetchCall{}, t.TempDir(), new(bool), nil)
			rt.builder = mountRefusingBuilder{fakeBuilder: &fakeBuilder{tag: "web:sha1"}, refused: c.refused}

			body := pushBody("refs/heads/main")
			req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github/web", strings.NewReader(string(body)))
			req.Header.Set("X-Hub-Signature-256", sign([]byte(created.WebhookSecret), body))
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, req)

			want := deploy.GainedMountsFor(c.refused).Error()
			if rec.Code != c.wantStatus || !strings.Contains(rec.Body.String(), want) {
				t.Fatalf("status = %d body = %q, want %d naming %q", rec.Code, rec.Body.String(), c.wantStatus, want)
			}
		})
	}
}
