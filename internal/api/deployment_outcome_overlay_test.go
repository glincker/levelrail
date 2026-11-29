package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

func seedOverlayRollout(t *testing.T, db *store.DB, app, reason string, serving bool) {
	t.Helper()
	ctx := context.Background()
	seedApp(t, db, app)
	fin := time.Now().UTC().Add(-time.Minute)
	a := store.DeployAttempt{
		ID: "att-" + app, ServiceName: app, Image: "img:v1", Source: store.DeployAttemptSourceManual,
		Status: store.DeployAttemptStatusSucceeded, StartedAt: fin.Add(-time.Minute), FinishedAt: &fin,
	}
	if serving {
		a.RolloutState = store.RolloutStateServing
	}
	if err := db.SaveDeployAttempt(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishDeployAttempt(ctx, a.ID, store.DeployAttemptStatusSucceeded, fin, ""); err != nil {
		t.Fatal(err)
	}
	if reason == "" {
		return
	}
	c := reconcile.Condition{Type: reconcile.ConditionTypeReady, Status: "False", Reason: reason, Message: "docker daemon unreachable", LastTransitionTime: time.Now().UTC()}
	if err := db.UpsertConditions(ctx, applicationControllerName(app), []reconcile.Condition{c}); err != nil {
		t.Fatal(err)
	}
}

func TestOverlayRolloutOutcome(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	seedOverlayRollout(t, db, "broken", "InspectFailed", false)
	seedOverlayRollout(t, db, "healthy", "Deployed", true)
	seedOverlayRollout(t, db, "rolling", "", false)
	rows, _, err := db.ListDeployments(context.Background(), store.DeploymentFilter{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	rt.overlayRolloutOutcome(context.Background(), rows)
	want := map[string]string{"broken": store.DeploymentFailed, "healthy": store.DeploymentReady, "rolling": store.DeploymentReady}
	if len(rows) != 3 {
		t.Fatalf("rows = %d", len(rows))
	}
	for _, d := range rows {
		if d.Status != want[d.Attempt.ServiceName] {
			t.Errorf("%s status = %q, want %q", d.Attempt.ServiceName, d.Status, want[d.Attempt.ServiceName])
		}
	}
}

func getOverlayJSON(t *testing.T, rt *Router, cookie *http.Cookie, path string, out any) {
	t.Helper()
	code, body := getOverview(t, rt, cookie, path)
	if code != http.StatusOK {
		t.Fatalf("%s: status %d: %s", path, code, body)
	}
	if err := json.Unmarshal(body, out); err != nil {
		t.Fatal(err)
	}
}

func TestHubShowsFailedRollout(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedOverlayRollout(t, db, "broken", "InspectFailed", false)
	h := getHub(t, rt, cookie, "")
	if len(h.Runs) != 1 || h.Runs[0].Status != "failed" {
		t.Fatalf("hub run = %+v, want status failed", h.Runs)
	}
	if got := hubIDs(getHub(t, rt, cookie, "?status=succeeded")); len(got) != 0 {
		t.Fatalf("succeeded filter kept the failed rollout: %v", got)
	}
}

func TestHubPaginationSurvivesDroppedOverlayRow(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedOverlayRollout(t, db, "d", "Deployed", true)
	seedOverlayRollout(t, db, "c", "Deployed", true)
	seedOverlayRollout(t, db, "b", "InspectFailed", false)
	seedOverlayRollout(t, db, "a", "Deployed", true)
	h := getHub(t, rt, cookie, "?status=succeeded&limit=2")
	if got := hubIDs(h); len(got) != 2 || got[0] != "att-a" || got[1] != "att-c" {
		t.Fatalf("page 1 = %v, want [att-a att-c]", got)
	}
	if h.NextCursor == "" {
		t.Fatal("next cursor dropped although att-d remains")
	}
	h2 := getHub(t, rt, cookie, "?status=succeeded&limit=2&cursor="+h.NextCursor)
	if got := hubIDs(h2); len(got) != 1 || got[0] != "att-d" || h2.NextCursor != "" {
		t.Fatalf("page 2 = %v cursor %q", got, h2.NextCursor)
	}
}

func TestDeploymentsListOverlay(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedOverlayRollout(t, db, "broken", "InspectFailed", false)
	seedOverlayRollout(t, db, "healthy", "Deployed", true)
	ids := func(q string) []string {
		var l deploymentListResponse
		getOverlayJSON(t, rt, cookie, "/api/v1/deployments"+q, &l)
		var out []string
		for _, it := range l.Items {
			out = append(out, it.ID+":"+it.Status)
		}
		return out
	}
	if got := ids(""); len(got) != 2 || got[0] != "att-healthy:ready" || got[1] != "att-broken:failed" {
		t.Fatalf("unfiltered = %v", got)
	}
	if got := ids("?status=failed"); len(got) != 1 || got[0] != "att-broken:failed" {
		t.Fatalf("failed filter = %v", got)
	}
	if got := ids("?status=ready"); len(got) != 1 || got[0] != "att-healthy:ready" {
		t.Fatalf("ready filter = %v", got)
	}
	var sum deploymentSummaryResponse
	getOverlayJSON(t, rt, cookie, "/api/v1/deployments/summary", &sum)
	if sum.Counts[store.DeploymentFailed] != 1 || sum.Counts[store.DeploymentReady] != 1 {
		t.Fatalf("summary counts = %v", sum.Counts)
	}
}

func TestDeployAttemptsListFlipsFailedRollout(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedOverlayRollout(t, db, "broken", "InspectFailed", false)
	var got []deployAttemptResource
	getOverlayJSON(t, rt, cookie, "/api/v1/apps/broken/deploy-attempts", &got)
	if len(got) != 1 || got[0].Status != store.DeployAttemptStatusFailed || got[0].Live {
		t.Fatalf("attempts = %+v, want failed and not live", got)
	}
}
