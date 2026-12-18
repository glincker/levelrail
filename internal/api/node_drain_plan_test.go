package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestDrainPlanListsMovesAndWritesNothing(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	seedNode(t, db, "node_1", "worker-1")
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceNode(ctx, "web", "node_1"); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/nodes/node_1/drain-plan", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	var got drainPlanResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 1 || got.Items[0].Name != "web" || got.Items[0].Kind != "app" || got.Moves+got.Stays != 1 {
		t.Fatalf("plan = %+v", got)
	}
	if got.Items[0].TargetNode == nil && got.Items[0].Reason == "" {
		t.Fatalf("an item that stays must say why: %+v", got.Items[0])
	}
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil || svc.NodeID != "node_1" {
		t.Fatalf("service moved by a plan: %+v, %v", svc, err)
	}
	if _, found, err := db.GetPlacementDecision(ctx, store.NodeMoveKindApp, "web"); err != nil || found {
		t.Fatalf("plan wrote a placement decision: found=%v err=%v", found, err)
	}
	if got, err := planReason(&errNoGPUTarget{reason: "no GPU node available"}); err != nil || got != "no GPU node available" {
		t.Fatalf("blocked reason = %q, %v", got, err)
	}
	if got, err := planReason(errors.New("sqlite: disk I/O error")); err == nil || got != "" {
		t.Fatalf("an unexpected error must not become a reason: %q, %v", got, err)
	}

	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/nodes/missing/drain-plan", ""))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing node = %d", rec.Code)
	}
}

func TestDrainPlanExplicitTargetMismatchStays(t *testing.T) {
	rt, db, cookie := newMultiNodeRouter(t)
	ctx := context.Background()
	seedMNNode(t, db, "n1", nil)
	seedMNNode(t, db, "n2", map[string]string{"disk": "hdd"})
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceNode(ctx, "web", "n1"); err != nil {
		t.Fatal(err)
	}
	if rec := mnDo(t, rt, cookie, http.MethodPut, "/api/v1/apps/web/placement", `{"node_selector":{"disk":"ssd"}}`); rec.Code != http.StatusOK {
		t.Fatalf("selector = %d %s", rec.Code, rec.Body.String())
	}
	rec := mnDo(t, rt, cookie, http.MethodGet, "/api/v1/nodes/n1/drain-plan?target_node_id=n2", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	var got drainPlanResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 1 || got.Items[0].TargetNode != nil || got.Items[0].Reason == "" || got.Stays != 1 {
		t.Fatalf("plan = %+v", got)
	}
}

func TestDrainPlanStoreErrorIs500(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedNode(t, db, "node_1", "worker-1")
	rt.apps = failingServiceLister{rt.apps}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/nodes/node_1/drain-plan", ""))
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "disk I/O") {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
}

type failingServiceLister struct{ AppStore }

func (failingServiceLister) ListDesiredServicesByNode(context.Context, string) ([]store.DesiredService, error) {
	return nil, errors.New("sqlite: disk I/O error")
}
