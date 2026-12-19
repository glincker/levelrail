package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

func seedBulkPromoteFixture(t *testing.T, db *store.DB) {
	t.Helper()
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "my-saas", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	for _, e := range []store.Environment{
		{ID: "env_stg", ProjectID: "proj_1", Name: "staging", CreatedAt: "2026-08-20T00:00:00Z"},
		{ID: "env_prod", ProjectID: "proj_1", Name: "production", Protected: true, CreatedAt: "2026-08-20T00:00:00Z"},
	} {
		if err := db.SaveEnvironment(ctx, e); err != nil {
			t.Fatalf("seed environment: %v", err)
		}
	}
	for name, spec := range map[string][2]string{
		"web-staging":    {"levelrail/web:2", "env_stg"},
		"web-production": {"levelrail/web:1", "env_prod"},
	} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: spec[0], Port: 3000}); err != nil {
			t.Fatalf("seed app: %v", err)
		}
		if err := db.UpdateServiceProject(ctx, name, "proj_1"); err != nil {
			t.Fatalf("assign project: %v", err)
		}
		if err := db.SetServiceEnvironment(ctx, name, spec[1]); err != nil {
			t.Fatalf("tag app: %v", err)
		}
	}
}

func bulkPromoteRequest(t *testing.T, rt *Router, c *http.Cookie, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, c, method, path, body))
	return rec
}

func TestBulkEnvironmentPromoteBatchApproval(t *testing.T) {
	rt, db := newTestRouter(t)
	requester := loginTestSession(t, rt, db)
	seedBulkPromoteFixture(t, db)

	rec := bulkPromoteRequest(t, rt, requester, http.MethodGet, "/api/v1/projects/proj_1/environments/promote-preview?from=env_stg&to=env_prod", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("preview: status = %d; body = %s", rec.Code, rec.Body.String())
	}
	var preview environmentPromotePreview
	if err := json.Unmarshal(rec.Body.Bytes(), &preview); err != nil {
		t.Fatalf("decode preview: %v", err)
	}
	if preview.Changed != 1 || !preview.NeedsApproval || len(preview.Apps) != 1 || preview.Apps[0].Status != bulkPromoteChanged {
		t.Fatalf("preview = %+v, want one changed app needing approval", preview)
	}

	rec = bulkPromoteRequest(t, rt, requester, http.MethodPost, "/api/v1/projects/proj_1/environments/promote", `{"from":"env_stg","to":"env_prod","confirm":true}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("promote: status = %d; body = %s", rec.Code, rec.Body.String())
	}
	var res environmentPromoteResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("decode promote: %v", err)
	}
	if res.BatchID == "" || res.Pending != 1 || res.Promoted != 0 {
		t.Fatalf("result = %+v, want one pending approval under one batch", res)
	}
	if svc, err := db.GetDesiredService(context.Background(), "web-production"); err != nil || svc.Image != "levelrail/web:1" {
		t.Fatalf("a protected promote must not change the target before approval: %v %+v", err, svc)
	}

	batchPath := "/api/v1/deploy-approvals/batches/" + res.BatchID + "/approve"
	rec = bulkPromoteRequest(t, rt, requester, http.MethodPost, batchPath, "")
	if rec.Code == http.StatusOK {
		var self approvalBatchResult
		if err := json.Unmarshal(rec.Body.Bytes(), &self); err != nil {
			t.Fatalf("decode self approval: %v", err)
		}
		if len(self.Approved) != 0 || len(self.Failed) != 1 {
			t.Fatalf("self approval = %+v, want it refused", self)
		}
	} else if rec.Code != http.StatusForbidden {
		t.Fatalf("self approval: status = %d, want a refusal; body = %s", rec.Code, rec.Body.String())
	}
	if svc, _ := db.GetDesiredService(context.Background(), "web-production"); svc.Image != "levelrail/web:1" {
		t.Fatalf("self approval changed the target: %q", svc.Image)
	}

	approver := storeUserWithAbilitiesForTest(t, db, "approver@example.com", []string{AbilityRead, AbilityDeploy})
	approverCookie := sessionCookieForTest(t, rt, approver.ID)
	rt.envProtect.grants.issue(approverCookie.Value, approver.ID, stepUpActionManage, "web-production", stepUpMethodPassword, time.Minute, time.Now())
	rec = bulkPromoteRequest(t, rt, approverCookie, http.MethodPost, batchPath, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("approve batch: status = %d; body = %s", rec.Code, rec.Body.String())
	}
	var out approvalBatchResult
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode batch: %v", err)
	}
	if len(out.Approved) != 1 || len(out.Failed) != 0 {
		t.Fatalf("batch = %+v, want one approved and none failed", out)
	}
	if svc, _ := db.GetDesiredService(context.Background(), "web-production"); svc.Image != "levelrail/web:2" {
		t.Fatalf("approved batch must promote the image, got %q", svc.Image)
	}
}

func TestBulkEnvironmentPromoteIdempotencyKeyReplays(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedBulkPromoteFixture(t, db)
	body := `{"from":"env_stg","to":"env_prod","confirm":true}`
	do := func() *httptest.ResponseRecorder {
		req := authedRequest(t, cookie, http.MethodPost, "/api/v1/projects/proj_1/environments/promote", body)
		req.Header.Set(headerIdempotencyKey, "promote-k1")
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec
	}
	first, second := do(), do()
	if first.Code != http.StatusAccepted || second.Code != http.StatusAccepted {
		t.Fatalf("statuses = %d, %d; body = %s", first.Code, second.Code, second.Body.String())
	}
	if second.Header().Get(headerIdempotentReplayed) != "true" || second.Body.String() != first.Body.String() {
		t.Fatalf("second call must replay the first result, got %q", second.Body.String())
	}
}

func TestBulkEnvironmentPromoteAuditsSoakOverride(t *testing.T) {
	t.Setenv("APP_PROMOTE_MIN_HEALTHY_DURATION", "1h")
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedBulkPromoteFixture(t, db)
	ctx := context.Background()
	if err := db.UpsertConditions(ctx, applicationControllerName("web-staging"), []reconcile.Condition{{Type: "Ready", Status: reconcile.ConditionTrue}}); err != nil {
		t.Fatalf("seed conditions: %v", err)
	}
	path := "/api/v1/projects/proj_1/environments/promote"
	rec := bulkPromoteRequest(t, rt, cookie, http.MethodPost, path, `{"from":"env_stg","to":"env_prod","confirm":true}`)
	if rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), bulkPromoteBlocked) {
		t.Fatalf("without override = %d %s, want the row blocked on the soak", rec.Code, rec.Body.String())
	}
	rec = bulkPromoteRequest(t, rt, cookie, http.MethodPost, path, `{"from":"env_stg","to":"env_prod","confirm":true,"override_soak":true}`)
	if rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), bulkPromotePending) {
		t.Fatalf("override = %d %s", rec.Code, rec.Body.String())
	}
	entries, err := db.ListAuditEntries(ctx, 50, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatalf("audit: %v", err)
	}
	for _, e := range entries {
		if e.Action == promoteSoakOverrideAction {
			return
		}
	}
	t.Errorf("no %s audit entry for the bulk override", promoteSoakOverrideAction)
}

func TestBulkEnvironmentPromoteBlocksOnEnvContract(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedBulkPromoteFixture(t, db)
	requireEnvKeyFor(t, db, "web-production", "NEED_ME")
	setEnvContractMode(rt, db, "block")

	rec := bulkPromoteRequest(t, rt, cookie, http.MethodPost, "/api/v1/projects/proj_1/environments/promote", `{"from":"env_stg","to":"env_prod","confirm":true}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("promote = %d %s", rec.Code, rec.Body.String())
	}
	var res environmentPromoteResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if res.Pending != 0 || len(res.Apps) != 1 || res.Apps[0].Status != bulkPromoteBlocked || !strings.Contains(res.Apps[0].Reason, "NEED_ME") {
		t.Fatalf("result = %+v, want the row blocked naming NEED_ME", res)
	}
}

func TestBulkEnvironmentPromoteWarnsOnEnvContract(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedBulkPromoteFixture(t, db)
	requireEnvKeyFor(t, db, "web-production", "NEED_ME")
	setEnvContractMode(rt, db, "warn")

	rec := bulkPromoteRequest(t, rt, cookie, http.MethodPost, "/api/v1/projects/proj_1/environments/promote", `{"from":"env_stg","to":"env_prod","confirm":true}`)
	var res environmentPromoteResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(res.Apps) != 1 || !slices.Contains(res.Apps[0].Warnings, "NEED_ME") {
		t.Fatalf("result = %s, want the row to carry the NEED_ME warning key", rec.Body.String())
	}
}
