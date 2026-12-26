package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func TestApplyStoredStaticSettings(t *testing.T) {
	rt, db := newTestRouterWithGitSourceSecrets(t, newFakeGitSourceSecrets())
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	connectGitSource(t, rt, cookie, `{"repo_url":"https://github.com/org/site.git","branch":"main","build_type":"static"}`)
	rec := layoutReq(t, rt, cookie, http.MethodPut, "/api/v1/apps/web/git-source/build", `{"build_type":"static","build_command":"npm run build","publish_dir":"dist"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}

	tests := []struct {
		name, app, repo, want string
	}{
		{"same url", "web", "https://github.com/org/site", "npm run build"},
		{"ssh form of the same repo", "web", "git@github.com:org/site.git", "npm run build"},
		{"other repo", "web", "https://github.com/org/other", ""},
		{"same path on another host", "web", "https://git.example.com/org/site", ""},
		{"unreadable url", "web", "file:///srv/site", ""},
		{"no git source", "none", "https://github.com/org/site", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buildReq deploy.Request
			if err := rt.applyStoredStaticSettings(t.Context(), tt.app, triggerBuildRequest{RepoURL: tt.repo}, spec.BuildStatic, &buildReq); err != nil {
				t.Fatal(err)
			}
			if buildReq.Service.Build.Command != tt.want {
				t.Fatalf("command = %q, want %q", buildReq.Service.Build.Command, tt.want)
			}
		})
	}

	rt.gitSources = failingGitSources{}
	var buildReq deploy.Request
	if err := rt.applyStoredStaticSettings(t.Context(), "web", triggerBuildRequest{}, spec.BuildStatic, &buildReq); err == nil {
		t.Fatal("a failed git source read must not be ignored")
	}
}

func TestStripLogEscapesBeforeMask(t *testing.T) {
	env := secretmask.New()
	env.Add("env-val-12345")
	for _, line := range []string{"env-val\x1b[31m-12345", "env-val\x1b[>4;2m-12345"} {
		if got := env.Mask(secretmask.Mask(stripLogEscapes(line))); strings.Contains(got, "12345") {
			t.Errorf("not masked: %q", got)
		}
	}
}

func TestComposeGuardsLANNameOnNewService(t *testing.T) {
	const public = "app.example.com"
	stubLANNetwork(t)
	f := previewDomainSetupFixture(t)
	if err := f.db.CreateStandaloneDomain(t.Context(), store.StandaloneDomain{Domain: public, Target: "127.0.0.1:3000", TargetKind: "port"}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.SetDomainBasicAuth(t.Context(), public, "ops"); err != nil {
		t.Fatal(err)
	}
	// A compose file gives one domain per service today, so the check is driven directly.
	svc := store.DesiredService{Name: "shop-web", Domains: []string{public, "web.local"}}
	rec := httptest.NewRecorder()
	if f.rt.refuseComposeLANNames(rec, httptest.NewRequest(http.MethodPost, "/", nil), nil, svc) ||
		rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "web.local") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}
