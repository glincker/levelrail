package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestPipelineApprovalAttention(t *testing.T) {
	t.Parallel()
	rt, db, _ := newPipelineRouter(t)
	ctx := t.Context()
	seedOverviewRuns(t, db, []overviewSeed{
		{"r1", "web", "ci", "push", store.PipelineStatusWaitingApproval, "", 3 * time.Minute},
		{"r2", "web", "ci", "push", store.PipelineStatusWaitingApproval, "", 2 * time.Minute},
		{"r3", "shop", "ci", "push", store.PipelineStatusWaitingApproval, "", time.Minute},
	})
	for _, app := range []string{"web", "shop"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: app, Image: "nginx:1", Port: 80}); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	for run, ttl := range map[string]time.Duration{"r1": time.Hour, "r2": -time.Hour, "r3": time.Hour} {
		if err := db.CreatePipelineJobs(ctx, []store.PipelineJob{{ID: run + "-j", RunID: run, Key: "gate", Status: store.PipelineStatusWaitingApproval}}); err != nil {
			t.Fatal(err)
		}
		exp := now.Add(ttl)
		if err := db.CreatePipelineApproval(ctx, store.PipelineApproval{RunID: run, JobID: run + "-j", RequiredAbility: AbilityDeploy, ExpiresAt: &exp, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/attention/feed", nil)
	req.Header.Set("Authorization", "Bearer "+limitedToken(t, db, []string{AbilityRead}, AbilityRead, "shop"))

	items := rt.pipelineApprovalAttentionItems(req, []string{AbilityRead}, now)
	if len(items) != 1 || items[0].Link != "/apps/web/pipelines/runs/r1" {
		t.Fatalf("items = %+v, want only the unexpired run of the visible app", items)
	}
	if p := items[0].Params; p["name"] != "web" || p["run"] != "r1" || p["approval"] == "" || p["approval"] == "0" {
		t.Fatalf("params = %v, want the app, run and gate to decide on", p)
	}
	if got := rt.pipelineApprovalAttentionItems(req, nil, now); got != nil {
		t.Fatalf("without read ability items = %+v", got)
	}
}
