package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestPipelineFailureAttention(t *testing.T) {
	t.Parallel()
	rt, db, _ := newPipelineRouter(t)
	ctx := t.Context()
	const failed, ok, cancelled = store.PipelineStatusFailed, store.PipelineStatusSucceeded, store.PipelineStatusCancelled
	seedOverviewRuns(t, db, []overviewSeed{
		// Two failures then a superseded run: one item, for the newest failure.
		{"n1", "web", "nightly", "schedule", failed, "", 3 * time.Hour},
		{"n2", "web", "nightly", "schedule", failed, "", 2 * time.Hour},
		{"n3", "web", "nightly", "push", cancelled, "", time.Hour},
		// Cleared by a later success.
		{"f1", "web", "fixed", "push", failed, "", 2 * time.Hour},
		{"f2", "web", "fixed", "manual", ok, "", time.Hour},
		// Pull request authors already see the status.
		{"p1", "web", "checks", "pull_request", failed, "", time.Hour},
		// Not visible to the limited token below.
		{"s1", "shop", "release", "tag", failed, "", time.Hour},
	})
	for _, app := range []string{"web", "shop"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: app, Image: "nginx:1", Port: 80}); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/attention/feed", nil)
	req.Header.Set("Authorization", "Bearer "+limitedToken(t, db, []string{AbilityRead}, AbilityRead, "shop"))
	now := time.Now().UTC()

	items := rt.pipelineFailureAttentionItems(req, []string{AbilityRead}, now)
	if len(items) != 1 || items[0].Link != "/apps/web/pipelines/runs/n2" || items[0].Params["runId"] != "n2" {
		t.Fatalf("items = %+v, want only the newest nightly failure of the visible app", items)
	}
	if got := rt.pipelineFailureAttentionItems(req, nil, now); got != nil {
		t.Fatalf("without read ability items = %+v", got)
	}
}
