package api

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func saveSearchPipeline(t *testing.T, db *store.DB, app, name string) string {
	t.Helper()
	p, err := db.CreatePipeline(context.Background(), store.Pipeline{ID: "pl_" + app + "_" + name, AppName: app, Name: name, YAML: "run: echo wombat-secret", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	return "pipeline:" + p.ID
}

func TestSearch_FindsPipelinesByNameOnly(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.pipelineStore = db
	cookie := loginTestSession(t, rt, db)
	seedSearchApps(t, db, "shop")
	ref := saveSearchPipeline(t, db, "shop", "nightly-report")

	if got := searchRefsAs(t, rt, cookie, "nightly-report"); !slices.Contains(got, ref) {
		t.Errorf("search lacks %q: %v", ref, got)
	}
	if got := searchRefsAs(t, rt, cookie, "kind:pipeline wombat"); len(got) != 0 {
		t.Errorf("pipeline YAML was indexed: %v", got)
	}
}

func TestSearch_PipelinesFollowTeamVisibility(t *testing.T) {
	f := newTeamFixture(t)
	f.rt.pipelineStore = f.db
	mine := saveSearchPipeline(t, f.db, appA, "zebra-build-a")
	other := saveSearchPipeline(t, f.db, appB, "zebra-build-b")

	for _, role := range allTeamRoles {
		got := searchRefsAs(t, f.rt, f.cookies[role], "kind:pipeline zebra")
		if !slices.Contains(got, mine) || slices.Contains(got, other) {
			t.Errorf("%s pipelines = %v", role, got)
		}
	}
}

func TestSearch_SafeTitleDropsURLUserInfo(t *testing.T) {
	got := searchSafeTitle("check https://admin:hunter2@example.test/health")
	if strings.Contains(got, "hunter2") || !strings.Contains(got, "https://example.test/health") {
		t.Errorf("searchSafeTitle = %q", got)
	}
}
