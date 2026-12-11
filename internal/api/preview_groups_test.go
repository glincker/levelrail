package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

func TestPreviewGroupsWatchPathsSiblingsAndTeardown(t *testing.T) {
	rt, db, _, _ := setUpPreviewApp(t)
	ctx := context.Background()
	cookie := loginTestSession(t, rt, db)
	setIngressDomains(t, &lifecycleFixture{rt: rt, db: db}, "apps.example.com", "")

	gs, err := db.GetGitSource(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	seedApp(t, db, "api")
	sibling := *gs
	sibling.ServiceName, sibling.DeployPaths = "api", []string{"api/**"}
	if err := db.SaveGitSource(ctx, sibling); err != nil {
		t.Fatal(err)
	}
	if err := db.SetGitSourcePreviewEnabled(ctx, "api", true); err != nil {
		t.Fatal(err)
	}
	stored, err := db.GetGitSource(ctx, "api")
	if err != nil {
		t.Fatal(err)
	}
	sibling = *stored
	sibling.DeployPaths = []string{"api/**"}

	files := []string{"web/main.go"}
	rt.prFiles = func(context.Context, string, int) ([]string, error) { return files, nil }
	ev := webhook.PullRequestEvent{Action: webhook.PullRequestOpened, Number: 42, HeadSHA: "sha1", HeadRef: "feature", BaseRef: "main"}
	if msg := rt.unwatchedPreviewMessage(ctx, "api", sibling, ev); msg == "" {
		t.Fatal("api must be skipped when no watched path changed")
	}
	files = []string{"api/x.go"}
	if msg := rt.unwatchedPreviewMessage(ctx, "api", sibling, ev); msg != "" {
		t.Fatalf("api skipped: %s", msg)
	}
	if got := rt.siblingPreviewURLs(ctx, "web", *gs, ev)["PREVIEW_URL_API"]; !strings.Contains(got, "api-pr-42") {
		t.Fatalf("sibling URL = %q", got)
	}

	for _, app := range []string{"web", "api"} {
		p := store.PreviewEnvironment{ID: "p-" + app, AppName: app, PRNumber: 42, PreviewAppID: previewAppName(app, 42), Status: store.PreviewStatusActive}
		if err := db.SavePreviewEnvironment(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/preview-groups/teardown", `{"repo":"github.com/org/web","pr_number":42}`))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"api","web"`) {
		t.Fatalf("teardown: %d %s", rec.Code, rec.Body.String())
	}
	if left, err := db.ListPreviewEnvironments(ctx); err != nil || len(left) != 0 {
		t.Fatalf("left = %v err %v", left, err)
	}
}
