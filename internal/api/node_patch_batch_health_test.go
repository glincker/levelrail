package api

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/hostpatch"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

func TestPatchBatchStopsWhenAppsDoNotComeBack(t *testing.T) {
	t.Setenv("APP_NODE_PATCH_APPS_SETTLE", "1ms")
	t.Setenv("APP_NODE_PATCH_APPS_WAIT", "100ms")
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	n1 := &batchPatchNode{status: hostpatch.RunSucceeded}
	body := patchBatchFixture(t, rt, db, cookie, map[string]*batchPatchNode{"n1": n1, "n2": {status: hostpatch.RunSucceeded}})
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 80}); err != nil {
		t.Fatalf("seed app: %v", err)
	}
	if err := db.UpdateServiceNode(ctx, "web", "n1"); err != nil {
		t.Fatalf("place app: %v", err)
	}
	ready := func(status reconcile.ConditionStatus) {
		cond := reconcile.Condition{Type: "Ready", Status: status, Reason: "Observed"}
		if err := db.UpsertConditions(ctx, applicationControllerName("web"), []reconcile.Condition{cond}); err != nil {
			t.Errorf("save condition: %v", err)
		}
	}
	ready(reconcile.ConditionTrue)
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "old", Image: "img:1", Port: 81}); err != nil {
		t.Fatalf("seed app: %v", err)
	}
	if err := db.UpdateServiceNode(ctx, "old", "n1"); err != nil {
		t.Fatalf("place app: %v", err)
	}
	down := reconcile.Condition{Type: "Ready", Status: reconcile.ConditionFalse, Reason: "Observed"}
	if err := db.UpsertConditions(ctx, applicationControllerName("old"), []reconcile.Condition{down}); err != nil {
		t.Fatalf("save condition: %v", err)
	}
	n1.onApply = func() { ready(reconcile.ConditionFalse) }

	if rec := patchDo(t, rt, cookie, http.MethodPost, "/api/v1/nodes/patch-batch", body); rec.Code != http.StatusAccepted {
		t.Fatalf("start: %d %s", rec.Code, rec.Body.String())
	}
	waitPatchPhase(t, rt, 0, patchPhaseWaitingApps)
	got := waitPatchBatch(t, rt)
	if sv := got.Servers[0]; !slices.Equal(sv.AlreadyDown, []string{"old"}) || sv.Phase != "" {
		t.Errorf("first server = %+v, want already down [old] and no phase once finished", sv)
	}
	if got.Status != patchRunFailed || !strings.Contains(got.Error, "did not become healthy again: web") {
		t.Fatalf("batch = %+v", got)
	}
	if got.Servers[1].Status != patchBatchSkipped {
		t.Errorf("second server = %s, want skipped", got.Servers[1].Status)
	}
}

func waitPatchPhase(t *testing.T, rt *Router, server int, phase string) {
	t.Helper()
	s := patchBatchStateFor(rt.patcher())
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		s.mu.Lock()
		got := s.current.clone()
		s.mu.Unlock()
		if got.Servers[server].Phase == phase {
			return
		}
		if got.Status != patchRunRunning {
			break
		}
	}
	t.Fatalf("server %d never reached phase %s", server, phase)
}
