package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/nodehealth"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

func seedNode(t *testing.T, db *store.DB, id, name string) {
	t.Helper()
	now := time.Now()
	if err := db.SaveNode(context.Background(), store.Node{
		ID: id, Name: name, Address: "10.0.0.1:9443", Status: store.NodeStatusPending,
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("seed node %q: %v", name, err)
	}
}

func TestHandleListNodes_Empty(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/nodes", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var got []nodeResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("got %d nodes, want 0", len(got))
	}
}

func TestHandleListNodes(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedNode(t, db, "node_b", "zebra")
	seedNode(t, db, "node_a", "alpha")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/nodes", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var got []nodeResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got) != 2 || got[0].Name != "alpha" || got[1].Name != "zebra" {
		t.Fatalf("got = %+v, want [alpha zebra] in that order", got)
	}
	if got[0].Status != string(store.NodeStatusPending) {
		t.Errorf("got[0].Status = %q, want %q", got[0].Status, store.NodeStatusPending)
	}
}

func TestHandleListNodes_IsLocal(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedNode(t, db, "node_a", "alpha")
	seedNode(t, db, "node_b", "beta")
	rt.SetLocalNodeID("node_b")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/nodes", ""))
	var got []nodeResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}

	for _, n := range got {
		want := n.ID == "node_b"
		if n.IsLocal != want {
			t.Errorf("node %q: IsLocal = %v, want %v", n.ID, n.IsLocal, want)
		}
	}
}

func TestHandleListNodes_TotalCountHeader(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedNode(t, db, "node_a", "alpha")
	seedNode(t, db, "node_b", "beta")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/nodes", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if got := rec.Header().Get("X-Total-Count"); got != "2" {
		t.Errorf("X-Total-Count = %q, want %q", got, "2")
	}
}

func TestHandleListNodes_Limit(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedNode(t, db, "node_a", "alpha")
	seedNode(t, db, "node_b", "beta")
	seedNode(t, db, "node_c", "gamma")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/nodes?limit=1", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if got := rec.Header().Get("X-Total-Count"); got != "3" {
		t.Errorf("X-Total-Count = %q, want %q (total before paging)", got, "3")
	}
	var got []nodeResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got) != 1 || got[0].Name != "alpha" {
		t.Fatalf("got = %+v, want one node (alpha)", got)
	}
}

func TestHandleListNodes_LimitOffset(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedNode(t, db, "node_a", "alpha")
	seedNode(t, db, "node_b", "beta")
	seedNode(t, db, "node_c", "gamma")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/nodes?limit=1&offset=1", ""))
	var got []nodeResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got) != 1 || got[0].Name != "beta" {
		t.Fatalf("got = %+v, want one node (beta)", got)
	}
}

func TestHandleListNodes_Query(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedNode(t, db, "node_a", "alpha")
	seedNode(t, db, "node_b", "beta")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/nodes?q=alp", ""))
	var got []nodeResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got) != 1 || got[0].Name != "alpha" {
		t.Fatalf("got = %+v, want one node (alpha)", got)
	}
}

func TestHandleGetNode(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedNode(t, db, "node_a", "alpha")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/nodes/node_a", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var got nodeResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.ID != "node_a" || got.Name != "alpha" {
		t.Errorf("got = %+v, want ID=node_a Name=alpha", got)
	}
	if got.IsLocal {
		t.Error("IsLocal = true, want false: no local node ID was set")
	}
}

func TestHandleGetNode_IsLocal(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedNode(t, db, "node_a", "alpha")
	rt.SetLocalNodeID("node_a")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/nodes/node_a", ""))
	var got nodeResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !got.IsLocal {
		t.Error("IsLocal = false, want true: SetLocalNodeID was set to this node's ID")
	}
}

// TestHandleGetNode_NoTelemetry_OmitsAlertStatus confirms alert_status is
// left out entirely (not a JSON null, not a false "all ok") when this
// control plane has no telemetry configured to evaluate against.
func TestHandleGetNode_NoTelemetry_OmitsAlertStatus(t *testing.T) {
	rt, db := newTestRouter(t) // no WithTelemetryQuerier, no WithNodeAlertThresholds
	cookie := loginTestSession(t, rt, db)
	seedNode(t, db, "node_a", "alpha")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/nodes/node_a", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got nodeResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.AlertStatus != nil {
		t.Errorf("AlertStatus = %+v, want nil when telemetry isn't configured", got.AlertStatus)
	}
}

// TestHandleGetNode_WithTelemetry_NoSamples_ReportsUnknown is the
// "collector hasn't run yet" case: alert_status must be present but
// every kind unknown, never a false "ok".
func TestHandleGetNode_WithTelemetry_NoSamples_ReportsUnknown(t *testing.T) {
	rt, db, _ := newTestRouterWithTelemetry(t)
	cookie := loginTestSession(t, rt, db)
	seedNode(t, db, "node_a", "alpha")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/nodes/node_a", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got nodeResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.AlertStatus == nil {
		t.Fatal("AlertStatus = nil, want a populated struct when telemetry is configured")
	}
	if got.AlertStatus.PatchStatus != "unknown" || got.AlertStatus.NodeDiskSpace != "unknown" || got.AlertStatus.NodeResourceUsage != "unknown" {
		t.Errorf("AlertStatus = %+v, want every kind unknown with no samples written yet", got.AlertStatus)
	}
}

// TestHandleGetNode_WithTelemetry_PatchOverThreshold_ReportsFiring is a
// live re-evaluation, not a stale rule value: writing a fresh sample and
// re-fetching the node must reflect it immediately, on the same request,
// with no rule and no engine tick involved at all.
func TestHandleGetNode_WithTelemetry_PatchOverThreshold_ReportsFiring(t *testing.T) {
	rt, db, tdb := newTestRouterWithTelemetry(t)
	cookie := loginTestSession(t, rt, db)
	seedNode(t, db, "node_a", "alpha")

	now := time.Now().UTC()
	if err := tdb.WriteSamples(context.Background(), []telemetry.Sample{
		{ResourceID: "node:node_a", Metric: telemetry.MetricOSSecurityPatchesAvailable, Timestamp: now, Value: 3},
	}); err != nil {
		t.Fatalf("seed samples: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/nodes/node_a", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got nodeResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.AlertStatus == nil || got.AlertStatus.PatchStatus != "firing" {
		t.Errorf("AlertStatus = %+v, want patch_status firing (3 security patches pending, default threshold is 1)", got.AlertStatus)
	}
}

func TestHandleGetNode_NotFound(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/nodes/nonexistent", ""))
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestHandleDeleteNode_Idempotent(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedNode(t, db, "node_a", "alpha")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/nodes/node_a", ""))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("first delete status = %d, want %d, body = %s", rec.Code, http.StatusNoContent, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/nodes/node_a", ""))
	if rec.Code != http.StatusNoContent {
		t.Errorf("second (already-gone) delete status = %d, want %d (idempotent)", rec.Code, http.StatusNoContent)
	}

	// Confirmed gone, not just a 204 the handler returned unconditionally.
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/nodes/node_a", ""))
	if rec.Code != http.StatusNotFound {
		t.Errorf("GetNode after delete status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestHandleSetNodeWorkloads_Success(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedNode(t, db, "node_a", "alpha")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/nodes/node_a/workloads",
		`{"accepts_app_workloads":false,"accepts_build_workloads":true}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var got nodeResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.AcceptsAppWorkloads != false || got.AcceptsBuildWorkloads != true {
		t.Errorf("got = %+v, want AcceptsAppWorkloads=false AcceptsBuildWorkloads=true", got)
	}

	stored, err := db.GetNode(context.Background(), "node_a")
	if err != nil {
		t.Fatalf("GetNode() error = %v", err)
	}
	if stored.AcceptsAppWorkloads != false || stored.AcceptsBuildWorkloads != true {
		t.Errorf("stored = %+v, want AcceptsAppWorkloads=false AcceptsBuildWorkloads=true", stored)
	}
}

func TestHandleSetNodeWorkloads_UnknownNode_NotFound(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/nodes/nonexistent/workloads",
		`{"accepts_app_workloads":true,"accepts_build_workloads":true}`))
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d, body = %s", rec.Code, http.StatusNotFound, rec.Body.String())
	}
}

func TestHandleSetNodeWorkloads_InvalidBody_BadRequest(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedNode(t, db, "node_a", "alpha")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/nodes/node_a/workloads", `not json`))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d, body = %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
}

func TestHandleCreateNodeJoinToken(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/nodes/join-tokens", ""))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	var got createNodeJoinTokenResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Token == "" {
		t.Error("Token is empty, want a generated plaintext token")
	}
	if !got.ExpiresAt.After(time.Now()) {
		t.Errorf("ExpiresAt = %v, want a time in the future", got.ExpiresAt)
	}

	// The plaintext must actually have landed in the store, hashed, not
	// just returned in the response and discarded.
	stored, err := db.GetNodeJoinTokenByHash(context.Background(), hashToken(got.Token))
	if err != nil {
		t.Fatalf("GetNodeJoinTokenByHash() error = %v", err)
	}
	if stored.UsedAt != nil {
		t.Error("stored.UsedAt is set, want nil for a freshly minted token")
	}
}

func TestHandleCreateNodeJoinToken_EachCallMintsADistinctToken(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	var tokens []string
	for range 2 {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/nodes/join-tokens", ""))
		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusCreated)
		}
		var got createNodeJoinTokenResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("decode: %v", err)
		}
		tokens = append(tokens, got.Token)
	}
	if tokens[0] == tokens[1] {
		t.Error("two mint calls returned the same plaintext token, want each call to mint a distinct one")
	}
}

func TestNodeRoutes_RequireAuth(t *testing.T) {
	rt, _ := newTestRouter(t)

	tests := []struct{ method, target string }{
		{http.MethodGet, "/api/v1/nodes"},
		{http.MethodGet, "/api/v1/nodes/some-id"},
		{http.MethodDelete, "/api/v1/nodes/some-id"},
		{http.MethodPut, "/api/v1/nodes/some-id/workloads"},
		{http.MethodPost, "/api/v1/nodes/join-tokens"},
	}
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.target, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.target, nil)
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Errorf("status = %d, want %d for an unauthenticated request", rec.Code, http.StatusUnauthorized)
			}
		})
	}
}

func TestNodeRoutes_PlainWriteToken_Forbidden(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	const plaintext = "write-scoped-token" //nolint:gosec // fake fixture, not a real credential
	if err := db.SaveAPIToken(ctx, store.APIToken{
		ID: "tok_write", Name: "writer", TokenHash: hashToken(plaintext), Abilities: []string{AbilityWrite}, CreatedAt: time.Now(),
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/nodes", nil)
	req.Header.Set("Authorization", "Bearer "+plaintext)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("status = %d, want %d: node routes are fleet-level, a plain write token must not reach them", rec.Code, http.StatusForbidden)
	}
}

func TestHandleCordonAndUncordonNode(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedNode(t, db, "node_1", "worker-1")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/nodes/node_1/cordon", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("cordon status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var got nodeResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Schedulable {
		t.Error("Schedulable = true after cordon, want false")
	}
	if got.Status != string(store.NodeStatusPending) {
		t.Errorf("Status = %q after cordon, want unchanged %q (cordon must not touch Status)", got.Status, store.NodeStatusPending)
	}

	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/nodes/node_1/uncordon", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("uncordon status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !got.Schedulable {
		t.Error("Schedulable = false after uncordon, want true")
	}
}

func TestHandleCordonNode_NotFound(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/nodes/nonexistent/cordon", ""))
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestHandleGetNodeHealth_EmptyBeforeAnyReconcile(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedNode(t, db, "node_1", "worker-1")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/nodes/node_1/health", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var got []reconcile.Condition
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("got %d conditions, want 0 before any reconcile has run", len(got))
	}
}

func TestHandleGetNodeHealth_SurfacesStoredCondition(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	seedNode(t, db, "node_1", "worker-1")

	if err := db.UpsertConditions(ctx, nodeHealthControllerName("node_1"), []reconcile.Condition{{
		Type: nodehealth.ConditionType, Status: reconcile.ConditionFalse, Reason: "HeartbeatStale", Message: "no heartbeat for 90s",
	}}); err != nil {
		t.Fatalf("seed condition: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/nodes/node_1/health", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var got []reconcile.Condition
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got) != 1 || got[0].Reason != "HeartbeatStale" || got[0].Status != reconcile.ConditionFalse {
		t.Fatalf("got = %+v, want one False/HeartbeatStale condition", got)
	}
}

func TestHandleGetNodeHealth_NotFound(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/nodes/nonexistent/health", ""))
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

// seedDrainableNodeAndDrain seeds nodeID plus one service and one
// database placed on it, then POSTs .../drain and requires 200 OK,
// returning the response for the caller's own assertions. Shared by
// TestHandleDrainNode_MovesServicesAndDatabases and
// TestHandleDrainNode_TeardownDispatchesOnDrainedNode's identical seed-
// then-drain setup.
func seedDrainableNodeAndDrain(t *testing.T, rt *Router, db *store.DB, cookie *http.Cookie, nodeID string) *httptest.ResponseRecorder {
	t.Helper()
	ctx := context.Background()
	seedNode(t, db, nodeID, "worker-1")

	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 3000}); err != nil {
		t.Fatalf("seed service: %v", err)
	}
	if err := db.UpdateServiceNode(ctx, "web", nodeID); err != nil {
		t.Fatalf("place service: %v", err)
	}
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"}); err != nil {
		t.Fatalf("seed database: %v", err)
	}
	if err := db.UpdateDatabaseNode(ctx, "main", nodeID); err != nil {
		t.Fatalf("place database: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/nodes/"+nodeID+"/drain", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	return rec
}

func TestHandleDrainNode_MovesServicesAndDatabases(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()

	rec := seedDrainableNodeAndDrain(t, rt, db, cookie, "node_1")

	var got drainNodeResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.TargetNodeID != "" {
		t.Errorf("TargetNodeID = %q, want empty (default local node)", got.TargetNodeID)
	}
	if got.AutoPlaced {
		t.Error("AutoPlaced = true, want false: no other node is registered, so this must fall back to local")
	}
	if len(got.MovedServices) != 1 || got.MovedServices[0] != "web" {
		t.Errorf("MovedServices = %v, want [web]", got.MovedServices)
	}
	if len(got.MovedDatabases) != 1 || got.MovedDatabases[0] != "main" {
		t.Errorf("MovedDatabases = %v, want [main]", got.MovedDatabases)
	}
	if len(got.Errors) != 0 {
		t.Errorf("Errors = %v, want none", got.Errors)
	}

	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatalf("GetDesiredService() error = %v", err)
	}
	if svc.NodeID != "" {
		t.Errorf("service NodeID = %q after drain, want empty (moved to local)", svc.NodeID)
	}
	dbase, err := db.GetDesiredDatabase(ctx, "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	if dbase.NodeID != "" {
		t.Errorf("database NodeID = %q after drain, want empty (moved to local)", dbase.NodeID)
	}

	// A node with nothing left placed on it is now safe to delete for
	// real: the exact "drain unblocks delete" contract handleDeleteNode's
	// own doc comment promises.
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/nodes/node_1", ""))
	if rec.Code != http.StatusNoContent {
		t.Errorf("delete-after-drain status = %d, want %d, body = %s", rec.Code, http.StatusNoContent, rec.Body.String())
	}
}

// TestHandleDrainNode_TeardownDispatchesOnDrainedNode proves each moved
// service and database gets its container on the DRAINED node (not the
// target) torn down, closing the gap handleDrainNode's own doc comment
// used to admit.
func TestHandleDrainNode_TeardownDispatchesOnDrainedNode(t *testing.T) {
	fake := &fakeExecAppRuntime{
		listByPrefixCalls:  make(chan struct{}, 4),
		inspectByNameCalls: make(chan struct{}, 4),
	}
	rt, db := newTestRouterWithExecRuntime(t, fake)
	cookie := loginTestSession(t, rt, db)

	seedDrainableNodeAndDrain(t, rt, db, cookie, "node_1")

	select {
	case <-fake.listByPrefixCalls:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for the service teardown to list containers on the drained node")
	}
	select {
	case <-fake.inspectByNameCalls:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for the database teardown to inspect the drained node's container")
	}
}

func TestHandleDrainNode_BusyDatabaseStays(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	seedNode(t, db, "node_busy", "busy")
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "busydb", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatalf("seed database: %v", err)
	}
	if err := db.UpdateDatabaseNode(ctx, "busydb", "node_busy"); err != nil {
		t.Fatalf("place database: %v", err)
	}
	clearBusy, ok := backup.TryMarkImport(backup.DatabaseBusyKey("busydb"))
	if !ok {
		t.Fatal("database already marked busy")
	}
	defer clearBusy()

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/nodes/node_busy/drain", ""))
	var got drainNodeResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v, body = %s", err, rec.Body.String())
	}
	if len(got.Blocked) != 1 || got.Blocked[0].Name != "busydb" || len(got.MovedDatabases) != 0 {
		t.Errorf("blocked = %v, moved = %v, want busydb blocked", got.Blocked, got.MovedDatabases)
	}
	d, err := db.GetDesiredDatabase(ctx, "busydb")
	if err != nil || d.NodeID != "node_busy" {
		t.Errorf("database = %+v, %v, want it left on node_busy", d, err)
	}
}

func TestHandleDrainNode_ToExplicitTarget(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	seedNode(t, db, "node_1", "worker-1")
	seedNode(t, db, "node_2", "worker-2")

	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 3000}); err != nil {
		t.Fatalf("seed service: %v", err)
	}
	if err := db.UpdateServiceNode(ctx, "web", "node_1"); err != nil {
		t.Fatalf("place service: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/nodes/node_1/drain?target_node_id=node_2", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatalf("GetDesiredService() error = %v", err)
	}
	if svc.NodeID != "node_2" {
		t.Errorf("service NodeID = %q after drain, want node_2", svc.NodeID)
	}
}

func TestHandleDrainNode_CordonedTarget_Rejected(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	seedNode(t, db, "node_1", "worker-1")
	seedNode(t, db, "node_2", "worker-2")
	if err := db.SetNodeSchedulable(ctx, "node_2", false); err != nil {
		t.Fatalf("cordon node_2: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/nodes/node_1/drain?target_node_id=node_2", ""))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
}

func TestHandleDrainNode_UnknownNode_NotFound(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/nodes/nonexistent/drain", ""))
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

// TestHandleDrainNode_AutoPlacementSpreadsAcrossNodes is the actual bug
// fix: target_node_id omitted with more than one eligible node registered
// must spread resources via per-resource least-loaded selection, not pile
// everything onto one node (previously: the local node by default).
// node_a and node_b start at equal load, so selectLeastLoadedNode's own
// deterministic tie-break (lexicographically smallest id) makes the
// resulting placement exact and assertable, not just "spread somehow".
func TestHandleDrainNode_AutoPlacementSpreadsAcrossNodes(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()

	seedNode(t, db, "node_1", "draining")
	seedOnlineNode(t, db, "node_a", "alpha", true)
	seedOnlineNode(t, db, "node_b", "bravo", true)

	for _, name := range []string{"svc1", "svc2", "svc3", "svc4"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "img:1", Port: 3000}); err != nil {
			t.Fatalf("seed service %s: %v", name, err)
		}
		if err := db.UpdateServiceNode(ctx, name, "node_1"); err != nil {
			t.Fatalf("place service %s: %v", name, err)
		}
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/nodes/node_1/drain", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var got drainNodeResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !got.AutoPlaced {
		t.Error("AutoPlaced = false, want true: multiple eligible nodes are registered")
	}
	if got.TargetNodeID != "" {
		t.Errorf("TargetNodeID = %q, want empty: resources may land on different nodes", got.TargetNodeID)
	}

	wantNode := map[string]string{"svc1": "node_a", "svc2": "node_b", "svc3": "node_a", "svc4": "node_b"}
	landedOn := map[string]int{}
	for name, want := range wantNode {
		svc, err := db.GetDesiredService(ctx, name)
		if err != nil {
			t.Fatalf("GetDesiredService(%s): %v", name, err)
		}
		landedOn[svc.NodeID]++
		if svc.NodeID != want {
			t.Errorf("%s NodeID = %q, want %q", name, svc.NodeID, want)
		}
	}
	if landedOn["node_a"] == 0 || landedOn["node_b"] == 0 {
		t.Errorf("landedOn = %v, want a real spread across both node_a and node_b, not piled on one", landedOn)
	}
}

// TestHandleDrainNode_ExplicitTargetHonoredWithMultipleEligibleNodes
// proves an explicit target_node_id still overrides auto-placement even
// when other eligible nodes exist that spread scheduling would otherwise
// have picked from.
func TestHandleDrainNode_ExplicitTargetHonoredWithMultipleEligibleNodes(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()

	seedNode(t, db, "node_1", "draining")
	seedOnlineNode(t, db, "node_a", "alpha", true)
	seedOnlineNode(t, db, "node_b", "bravo", true)

	for _, name := range []string{"svc1", "svc2", "svc3"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "img:1", Port: 3000}); err != nil {
			t.Fatalf("seed service %s: %v", name, err)
		}
		if err := db.UpdateServiceNode(ctx, name, "node_1"); err != nil {
			t.Fatalf("place service %s: %v", name, err)
		}
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/nodes/node_1/drain?target_node_id=node_b", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var got drainNodeResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.AutoPlaced {
		t.Error("AutoPlaced = true, want false: target_node_id was explicit")
	}
	if got.TargetNodeID != "node_b" {
		t.Errorf("TargetNodeID = %q, want node_b", got.TargetNodeID)
	}

	for _, name := range []string{"svc1", "svc2", "svc3"} {
		svc, err := db.GetDesiredService(ctx, name)
		if err != nil {
			t.Fatalf("GetDesiredService(%s): %v", name, err)
		}
		if svc.NodeID != "node_b" {
			t.Errorf("%s NodeID = %q, want node_b (explicit target must not be spread)", name, svc.NodeID)
		}
	}
}

// TestHandleDrainNode_AutoPlacementSingleOtherNode covers autoPlaceNode's
// own "one eligible node: selected regardless of load" fallback, applied
// per resource: with exactly one other eligible node registered, every
// resource lands on it.
func TestHandleDrainNode_AutoPlacementSingleOtherNode(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()

	seedNode(t, db, "node_1", "draining")
	seedOnlineNode(t, db, "node_a", "alpha", true)

	for _, name := range []string{"svc1", "svc2"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "img:1", Port: 3000}); err != nil {
			t.Fatalf("seed service %s: %v", name, err)
		}
		if err := db.UpdateServiceNode(ctx, name, "node_1"); err != nil {
			t.Fatalf("place service %s: %v", name, err)
		}
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/nodes/node_1/drain", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var got drainNodeResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !got.AutoPlaced {
		t.Error("AutoPlaced = false, want true: one other eligible node is registered")
	}

	for _, name := range []string{"svc1", "svc2"} {
		svc, err := db.GetDesiredService(ctx, name)
		if err != nil {
			t.Fatalf("GetDesiredService(%s): %v", name, err)
		}
		if svc.NodeID != "node_a" {
			t.Errorf("%s NodeID = %q, want node_a", name, svc.NodeID)
		}
	}
}

// TestHandleDrainNode_AutoPlacementDisabled_FallsBackToLocal mirrors
// TestRouter_AutoPlaceNode's "disabled: local even with other nodes
// registered" case: WithAutoPlacement(false) must disable per-resource
// drain placement the same way it disables create placement, not just
// leave drain with its own separate on/off behavior.
func TestHandleDrainNode_AutoPlacementDisabled_FallsBackToLocal(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.autoPlacementEnabled = false
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()

	seedNode(t, db, "node_1", "draining")
	seedOnlineNode(t, db, "node_a", "alpha", true)
	seedOnlineNode(t, db, "node_b", "bravo", true)

	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 3000}); err != nil {
		t.Fatalf("seed service: %v", err)
	}
	if err := db.UpdateServiceNode(ctx, "web", "node_1"); err != nil {
		t.Fatalf("place service: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/nodes/node_1/drain", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var got drainNodeResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.AutoPlaced {
		t.Error("AutoPlaced = true, want false: auto-placement is disabled")
	}

	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatalf("GetDesiredService: %v", err)
	}
	if svc.NodeID != "" {
		t.Errorf("service NodeID = %q, want empty (local): auto-placement is disabled", svc.NodeID)
	}
}

// fakeDrainAppStore and fakeDrainDatabaseStore/fakeDrainNodeStore below
// are hand-written fakes (the same "not a mocking framework" convention
// internal/reconcile/database's own fakeStore already establishes),
// used only by TestHandleDrainNode_PartialFailure: every other test in
// this file exercises handleDrainNode through the real store, but a
// real *store.DB has no way to make UpdateServiceNode fail for
// specifically the second of three services on demand, which is exactly
// the case worth testing ("moving service 2 of 3 off a
// node fails partway through"). A fake store, controlled per-call, is
// the direct way to force that.
type fakeDrainAppStore struct {
	services     []store.DesiredService
	failOnUpdate map[string]error
	updateCalls  []string
}

func (f *fakeDrainAppStore) SaveDesiredService(context.Context, store.DesiredService) error {
	return nil
}
func (f *fakeDrainAppStore) GetDesiredService(context.Context, string) (*store.DesiredService, error) {
	return nil, store.ErrServiceNotFound
}
func (f *fakeDrainAppStore) ListDesiredServices(context.Context) ([]store.DesiredService, error) {
	return nil, nil
}
func (f *fakeDrainAppStore) DeleteDesiredService(context.Context, string) error { return nil }
func (f *fakeDrainAppStore) ListAppStreamsForService(context.Context, string) ([]store.AppStream, error) {
	return nil, nil
}
func (f *fakeDrainAppStore) UpdateServiceNode(_ context.Context, name, _ string) error {
	f.updateCalls = append(f.updateCalls, name)
	if err, ok := f.failOnUpdate[name]; ok {
		return err
	}
	return nil
}
func (f *fakeDrainAppStore) ListDesiredServicesByNode(context.Context, string) ([]store.DesiredService, error) {
	return f.services, nil
}
func (f *fakeDrainAppStore) ListDesiredServicesByProject(context.Context, string) ([]store.DesiredService, error) {
	return nil, nil
}
func (f *fakeDrainAppStore) ListDesiredServicesByEnvironment(context.Context, string) ([]store.DesiredService, error) {
	return nil, nil
}
func (f *fakeDrainAppStore) RestartService(context.Context, string) error { return nil }
func (f *fakeDrainAppStore) UpdateServiceProject(context.Context, string, string) error {
	return nil
}
func (f *fakeDrainAppStore) UpdateServiceStorageTarget(context.Context, string, string) error {
	return nil
}
func (f *fakeDrainAppStore) UpdateServiceDatabaseAttachment(context.Context, string, *store.DatabaseAttachment) error {
	return nil
}
func (f *fakeDrainAppStore) SetServiceAutoRollbackOnCrashloop(context.Context, string, bool) error {
	return nil
}
func (f *fakeDrainAppStore) SetServiceAutoRollbackOnSLOBurn(context.Context, string, string) error {
	return nil
}
func (f *fakeDrainAppStore) SetServiceExecEnabled(context.Context, string, bool) error {
	return nil
}
func (f *fakeDrainAppStore) SetServiceBadgeEnabled(context.Context, string, bool) error {
	return nil
}
func (f *fakeDrainAppStore) SetServiceVaultEnvVar(context.Context, string, string, *store.VaultEnvRef) error {
	return nil
}
func (f *fakeDrainAppStore) SetServiceDatabaseEnvVar(context.Context, string, string, *store.DatabaseEnvRef) error {
	return nil
}
func (f *fakeDrainAppStore) UpdateServiceSuspended(context.Context, string, bool) error {
	return nil
}
func (f *fakeDrainAppStore) UpdateServiceApp(context.Context, string, string) error {
	return nil
}
func (f *fakeDrainAppStore) UpdateServiceLogDrain(context.Context, string, *store.LogDrain) error {
	return nil
}
func (f *fakeDrainAppStore) SetServicePreviewEnvOverride(context.Context, string, string, *string) error {
	return nil
}
func (f *fakeDrainAppStore) UpdateServiceEgressPolicy(context.Context, string, *store.ServiceEgressPolicy) error {
	return nil
}
func (f *fakeDrainAppStore) UpdateServiceVolumes(context.Context, string, []store.ServiceVolume) error {
	return nil
}

type fakeDrainDatabaseStore struct{}

func (fakeDrainDatabaseStore) GetDatabaseFence(context.Context, string) (*store.DatabaseFence, error) {
	return nil, nil
}
func (fakeDrainDatabaseStore) LockDatabaseFence(string) func() { return func() {} }

func (fakeDrainDatabaseStore) SaveDesiredDatabase(context.Context, store.DesiredDatabase) error {
	return nil
}
func (fakeDrainDatabaseStore) GetDesiredDatabase(context.Context, string) (*store.DesiredDatabase, error) {
	return nil, store.ErrDatabaseNotFound
}
func (fakeDrainDatabaseStore) ListDesiredDatabases(context.Context) ([]store.DesiredDatabase, error) {
	return nil, nil
}
func (fakeDrainDatabaseStore) DeleteDesiredDatabase(context.Context, string) error { return nil }
func (fakeDrainDatabaseStore) UpdateDatabaseNode(context.Context, string, string) error {
	return nil
}
func (fakeDrainDatabaseStore) ListDesiredDatabasesByNode(context.Context, string) ([]store.DesiredDatabase, error) {
	return nil, nil
}
func (fakeDrainDatabaseStore) ListDesiredDatabasesByProject(context.Context, string) ([]store.DesiredDatabase, error) {
	return nil, nil
}
func (fakeDrainDatabaseStore) StartDatabaseUnlessUpgrading(context.Context, string) error {
	return nil
}

func (fakeDrainDatabaseStore) UpdateDatabaseSuspended(context.Context, string, bool) error {
	return nil
}
func (fakeDrainDatabaseStore) UpdateDatabaseProject(context.Context, string, string) error {
	return nil
}
func (fakeDrainDatabaseStore) SetDatabaseBackupSchedule(context.Context, string, string, string, int, int) error {
	return nil
}
func (fakeDrainDatabaseStore) SetDatabaseBackupPaused(context.Context, string, bool) error {
	return nil
}
func (fakeDrainDatabaseStore) SetDatabasePITR(context.Context, string, bool, string) error {
	return nil
}
func (fakeDrainDatabaseStore) SetDatabasePublicAccess(context.Context, string, bool, int, string) (int, error) {
	return 0, nil
}

type fakeDrainNodeStore struct {
	node *store.Node
}

func (f *fakeDrainNodeStore) ListNodes(context.Context) ([]store.Node, error) { return nil, nil }
func (f *fakeDrainNodeStore) GetNode(_ context.Context, id string) (*store.Node, error) {
	if f.node != nil && f.node.ID == id {
		cp := *f.node
		return &cp, nil
	}
	return nil, store.ErrNodeNotFound
}
func (f *fakeDrainNodeStore) DeleteNode(context.Context, string) error { return nil }
func (f *fakeDrainNodeStore) RevokeNodeCert(context.Context, string, time.Time) error {
	return nil
}
func (f *fakeDrainNodeStore) SaveNodeJoinToken(context.Context, store.NodeJoinToken) error {
	return nil
}
func (f *fakeDrainNodeStore) SetNodeSchedulable(context.Context, string, bool) error { return nil }
func (f *fakeDrainNodeStore) UpdateNodeWorkloads(context.Context, string, bool, bool) error {
	return nil
}
func (f *fakeDrainNodeStore) UpdateNodeRegion(context.Context, string, string) error { return nil }
func (f *fakeDrainNodeStore) UpdateNodeFailureDomain(context.Context, string, string, string, string) error {
	return nil
}

// TestHandleDrainNode_PartialFailure is the exact scenario worth
// covering: moving service 2 of 3 off a node fails partway through.
// Reconcile must (a) surface the failure rather than silently reporting
// full success, (b) keep going and still attempt every remaining
// service rather than stopping at the first error, and (c) leave every
// service that did succeed actually moved.
func TestHandleDrainNode_PartialFailure(t *testing.T) {
	apps := &fakeDrainAppStore{
		services: []store.DesiredService{
			{Name: "api", NodeID: "node_1"},
			{Name: "web", NodeID: "node_1"},
			{Name: "worker", NodeID: "node_1"},
		},
		failOnUpdate: map[string]error{"web": errors.New("write conflict")},
	}
	nodes := &fakeDrainNodeStore{node: &store.Node{ID: "node_1", Name: "worker-1", Schedulable: true}}

	rt := &Router{
		logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		apps:      apps,
		databases: fakeDrainDatabaseStore{},
		nodes:     nodes,
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/nodes/node_1/drain", nil)
	req.SetPathValue("id", "node_1")
	rec := httptest.NewRecorder()
	rt.handleDrainNode(rec, req)

	if rec.Code != http.StatusMultiStatus {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusMultiStatus, rec.Body.String())
	}

	var got drainNodeResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.MovedServices) != 2 || got.MovedServices[0] != "api" || got.MovedServices[1] != "worker" {
		t.Fatalf("MovedServices = %v, want [api worker] (drain must continue past the one failure)", got.MovedServices)
	}
	if len(got.Errors) != 1 {
		t.Fatalf("Errors = %v, want exactly 1 entry for the failed service", got.Errors)
	}
	if len(apps.updateCalls) != 3 {
		t.Fatalf("UpdateServiceNode call count = %d, want 3: every listed service must be attempted, not just the ones before the failure", len(apps.updateCalls))
	}
}

func TestHandleDeleteNode_BlockedByDatabaseCopyOrModel(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	seedNode(t, db, "node_copy", "copy")
	seedNode(t, db, "node_gpu", "gpu")
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "pg", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatalf("seed database: %v", err)
	}
	if err := db.AddDatabaseCopy(ctx, "pg", "zone-a", "node_copy", "zone-b"); err != nil {
		t.Fatalf("add copy: %v", err)
	}
	if err := db.SaveModel(ctx, store.Model{Name: "llm", Engine: "ollama", ModelRef: "llama3", NodeID: "node_gpu"}); err != nil {
		t.Fatalf("seed model: %v", err)
	}

	for _, path := range []string{"/api/v1/nodes/node_copy", "/api/v1/nodes/node_gpu?force=true"} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, path, ""))
		if rec.Code != http.StatusConflict {
			t.Errorf("DELETE %s status = %d, want %d, body = %s", path, rec.Code, http.StatusConflict, rec.Body.String())
		}
	}
	for _, id := range []string{"node_copy", "node_gpu"} {
		if _, err := db.GetNode(ctx, id); err != nil {
			t.Errorf("GetNode(%s) = %v, want the node kept", id, err)
		}
	}
}

func TestHandleDeleteNode_BlockedByPlacement(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	seedNode(t, db, "node_1", "worker-1")

	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 3000}); err != nil {
		t.Fatalf("seed service: %v", err)
	}
	if err := db.UpdateServiceNode(ctx, "web", "node_1"); err != nil {
		t.Fatalf("place service: %v", err)
	}

	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatalf("seed database: %v", err)
	}
	if err := db.UpdateDatabaseNode(ctx, "main", "node_1"); err != nil {
		t.Fatalf("place database: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/nodes/node_1", ""))
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusConflict, rec.Body.String())
	}
	for _, want := range []string{"(web)", "(main)"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("body = %s, want %s named", rec.Body.String(), want)
		}
	}

	// Refused delete must not have removed the node.
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/nodes/node_1", ""))
	if rec.Code != http.StatusOK {
		t.Errorf("GetNode after refused delete status = %d, want %d (node must still exist)", rec.Code, http.StatusOK)
	}
}

func TestNodeRoutes_RootToken_Succeeds(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	const plaintext = "root-scoped-token" //nolint:gosec // fake fixture, not a real credential
	if err := db.SaveAPIToken(ctx, store.APIToken{
		ID: "tok_root", Name: "root", TokenHash: hashToken(plaintext), Abilities: []string{AbilityRoot}, CreatedAt: time.Now(),
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/nodes", nil)
	req.Header.Set("Authorization", "Bearer "+plaintext)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
}

func (f *fakeDrainAppStore) SetServiceSelfHealOverride(context.Context, string, string) error {
	return nil
}

func (f *fakeDrainAppStore) UpdateServiceHealth(context.Context, string, *store.ServiceHealth) error {
	return nil
}

func (f *fakeDrainAppStore) SetServiceBranchEnvOverride(context.Context, string, string, string, string, bool) (string, error) {
	return "", nil
}

func (f *fakeDrainAppStore) DeleteServiceBranchEnvOverride(context.Context, string, string) error {
	return nil
}

func (f *fakeDrainAppStore) ListServiceBranchEnvOverrides(context.Context, string) ([]store.ServiceBranchEnvOverride, error) {
	return nil, nil
}

func TestNodeStatusReason(t *testing.T) {
	now := time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC)
	seen := now.Add(-time.Minute)
	tests := []struct {
		name string
		node store.Node
		want string
	}{
		{"old pending never seen", store.Node{Status: store.NodeStatusPending, CreatedAt: now.Add(-time.Hour)}, nodeReasonEnrolledNeverConnected},
		{"fresh pending", store.Node{Status: store.NodeStatusPending, CreatedAt: now.Add(-time.Minute)}, ""},
		{"pending but seen", store.Node{Status: store.NodeStatusPending, CreatedAt: now.Add(-time.Hour), LastSeenAt: &seen}, ""},
		{"online", store.Node{Status: store.NodeStatusOnline, CreatedAt: now.Add(-time.Hour)}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := nodeStatusReason(tt.node, now, 5*time.Minute); got != tt.want {
				t.Errorf("nodeStatusReason() = %q, want %q", got, tt.want)
			}
		})
	}
}
