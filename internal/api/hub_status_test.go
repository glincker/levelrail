package api

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func seedHubDeployStatus(t *testing.T, db *store.DB, id, status string, age time.Duration) {
	t.Helper()
	seedApp(t, db, "web")
	if err := db.SaveDeployAttempt(context.Background(), store.DeployAttempt{
		ID: id, ServiceName: "web", Image: "img:v1", Source: store.DeployAttemptSourceManual,
		Status: status, StartedAt: time.Now().UTC().Add(-age),
	}); err != nil {
		t.Fatalf("seed deploy: %v", err)
	}
}

func seedHubStatusMix(t *testing.T, db *store.DB) {
	t.Helper()
	seedOverviewRuns(t, db, []overviewSeed{
		{"p-run", "web", "ci", "push", store.PipelineStatusRunning, "", 6 * time.Minute},
		{"p-ok", "web", "ci", "push", store.PipelineStatusSucceeded, "", 5 * time.Minute},
		{"p-stop", "web", "ci", "push", store.PipelineStatusCancelled, "", 4 * time.Minute},
	})
	seedHubDeployStatus(t, db, "d-run", store.DeployAttemptStatusRunning, 3*time.Minute)
	seedHubDeployStatus(t, db, "d-ok", store.DeployAttemptStatusSucceeded, 2*time.Minute)
	seedHubDeployStatus(t, db, "d-stop", store.DeployAttemptStatusCanceled, 1*time.Minute)
}

func TestHub_StatusWordsSpanBothSources(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedHubStatusMix(t, db)
	for status, want := range map[string][]string{
		"running":   {"d-run", "p-run"},
		"succeeded": {"d-ok", "p-ok"},
		"cancelled": {"d-stop", "p-stop"},
	} {
		got := hubIDs(getHub(t, rt, cookie, "?status="+status))
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("status=%s rows = %v, want %v", status, got, want)
		}
	}
}

func TestHub_StatusFilterPagesWithCursor(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedOverviewRuns(t, db, []overviewSeed{
		{"p1", "web", "ci", "push", store.PipelineStatusRunning, "", 4 * time.Minute},
		{"p2", "web", "ci", "push", store.PipelineStatusRunning, "", 2 * time.Minute},
	})
	seedHubDeployStatus(t, db, "d1", store.DeployAttemptStatusRunning, 3*time.Minute)
	seedHubDeployStatus(t, db, "d2", store.DeployAttemptStatusRunning, 1*time.Minute)
	seedHubDeployStatus(t, db, "d-done", store.DeployAttemptStatusSucceeded, 30*time.Second)

	var all []string
	cursor := ""
	for page := 0; page < 5; page++ {
		h := getHub(t, rt, cookie, "?status=running&limit=2&cursor="+cursor)
		all = append(all, hubIDs(h)...)
		if h.NextCursor == "" {
			break
		}
		cursor = h.NextCursor
	}
	if want := []string{"d2", "p2", "d1", "p1"}; !slices.Equal(all, want) {
		t.Fatalf("paged = %v, want %v", all, want)
	}
}

func TestHub_UnknownStatusIs400(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	cookie := loginTestSession(t, rt, db)
	for _, q := range []string{"?status=done", "?status=Running", "?status=canceled-ish"} {
		if code, _ := getOverview(t, rt, cookie, "/api/v1/hub"+q); code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", q, code)
		}
	}
}
