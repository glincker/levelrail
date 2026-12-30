package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/preflight"
	"github.com/glincker/levelrail/internal/store"
)

func TestCriticalNodeBlocksCreateApplyPendingAndPreflight(t *testing.T) {
	rt, db, cookie := newTimelineRouter(t)
	snapshotFor(t, db, nil)
	putApp(t, rt, cookie, `{"image":"nginx:1","port":80,"env":{"A":"2"}}`)

	rt.SetNodeGuardrails(db, nil)
	rt.dataDir = t.TempDir()
	all := 100.0
	if err := db.SetNodeGuardrails(context.Background(), store.NodeGuardrails{NodeID: NodeGuardrailLocalID, DiskWarnFreePct: &all, DiskCritFreePct: &all}, time.Now()); err != nil {
		t.Fatal(err)
	}
	before, _, _ := rwRestarts(t, db)

	if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/apps", `{"name":"fresh","image":"nginx:1","port":80}`, nil); code != http.StatusInsufficientStorage {
		t.Errorf("create = %d, want 507", code)
	}
	if _, err := db.GetDesiredService(context.Background(), "fresh"); err == nil {
		t.Error("a refused create must not save the app")
	}
	if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/apply-pending", "", nil); code != http.StatusInsufficientStorage {
		t.Errorf("apply-pending = %d, want 507", code)
	}
	if after, _, _ := rwRestarts(t, db); after != before {
		t.Error("a refused apply must not restart the app")
	}

	var rep preflight.Report
	if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/preflight", `{"name":"fresh"}`, &rep); code != http.StatusOK {
		t.Fatalf("preflight = %d", code)
	}
	var blocked bool
	for _, c := range rep.Checks {
		blocked = blocked || (c.ID == "capacity" && c.Status == preflight.StatusFail)
		if c.ID == "disk" {
			t.Errorf("disk check beside a capacity refusal: %+v", c)
		}
	}
	if !blocked {
		t.Errorf("preflight does not report the block: %+v", rep.Checks)
	}
}

func fillNode(t *testing.T, rt *Router, db *store.DB) {
	t.Helper()
	rt.SetNodeGuardrails(db, nil)
	rt.dataDir = t.TempDir()
	all := 100.0
	if err := db.SetNodeGuardrails(context.Background(), store.NodeGuardrails{NodeID: NodeGuardrailLocalID, DiskWarnFreePct: &all, DiskCritFreePct: &all}, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func refusedAttempts(t *testing.T, db *store.DB, app string) int {
	t.Helper()
	rows, err := db.ListDeployAttempts(context.Background(), app)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, a := range rows {
		if a.Status == store.DeployAttemptStatusRefused {
			n++
		}
	}
	return n
}

func TestCriticalNodeBlocksUnattendedAndPromotedDeploys(t *testing.T) {
	rt, db, _ := newTimelineRouter(t)
	fillNode(t, rt, db)
	ctx := context.Background()
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}

	_, err = rt.executeConfirmedDeploy(ctx, *svc, "nginx:2", confirmedDeployOptions{source: store.DeployAttemptSourceSchedule})
	if msg, ok := deployRefusal(err); !ok || !strings.Contains(msg, "out of room") {
		t.Errorf("deploy error = %v, want the node refusal", err)
	}
	_, err = rt.applyPromotion(ctx, promoteResolution{source: *svc, target: *svc}, nil, "nginx:2", false, "tester")
	if _, ok := nodeFullRefusal(err); !ok {
		t.Errorf("promotion error = %v, want the node refusal", err)
	}
	if got := refusedAttempts(t, db, "web"); got != 2 {
		t.Errorf("refused attempts = %d, want 2", got)
	}
	if after, _ := db.GetDesiredService(ctx, "web"); after.Image != svc.Image {
		t.Errorf("image = %q, want unchanged", after.Image)
	}

	if _, err := rt.executeConfirmedDeploy(ctx, *svc, "nginx:0", confirmedDeployOptions{rollback: true}); err != nil {
		t.Errorf("rollback on a full node = %v", err)
	}
}

func TestCriticalNodeBlocksComposeRedeployAndNewDatabase(t *testing.T) {
	rt, db, cookie := newTimelineRouter(t)
	const file = "services:\n  api:\n    image: nginx:1\n"
	if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/apps/stack/compose", file, nil); code >= http.StatusBadRequest {
		t.Fatalf("first compose deploy = %d", code)
	}
	fillNode(t, rt, db)
	ctx := context.Background()

	if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/apps/stack/compose", strings.Replace(file, "nginx:1", "nginx:2", 1), nil); code != http.StatusInsufficientStorage {
		t.Errorf("compose update = %d, want 507", code)
	}
	if svc, err := db.GetDesiredService(ctx, "stack-api"); err != nil || svc.Image != "nginx:1" {
		t.Errorf("member after refusal = %+v, %v", svc, err)
	}
	if got := refusedAttempts(t, db, "stack-api"); got != 1 {
		t.Errorf("refused attempts = %d, want 1", got)
	}
	if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/apps/stack/compose/redeploy", "{}", nil); code != http.StatusInsufficientStorage {
		t.Errorf("compose redeploy = %d, want 507", code)
	}
	if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/databases", `{"name":"stock","engine":"postgres","version":"16"}`, nil); code != http.StatusInsufficientStorage {
		t.Errorf("create database = %d, want 507", code)
	}
	if _, err := db.GetDesiredDatabase(ctx, "stock"); err == nil {
		t.Error("a refused database must not be saved")
	}
}

func TestCriticalNodeBlocksGitPushDeploy(t *testing.T) {
	rt, db, _, gs := newWebhookQueueRouter(t)
	fillNode(t, rt, db)

	status, msg := rt.deployFromGitSource(context.Background(), "web", gs, "deadbeef", "deadbeef", nil)
	if status != http.StatusInsufficientStorage || !strings.Contains(msg, "out of room") {
		t.Fatalf("got %d %q", status, msg)
	}
	if got := refusedAttempts(t, db, "web"); got != 1 {
		t.Errorf("refused attempts = %d, want 1", got)
	}
}
