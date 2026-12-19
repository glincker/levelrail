package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func seedPromotionHistoryFixture(t *testing.T, db *store.DB) {
	t.Helper()
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "my-saas", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	for _, e := range []store.Environment{
		{ID: "env_a", ProjectID: "proj_1", Name: "alpha", CreatedAt: "2026-08-20T00:00:00Z"},
		{ID: "env_b", ProjectID: "proj_1", Name: "beta", CreatedAt: "2026-08-20T00:00:00Z"},
		{ID: "env_prod", ProjectID: "proj_1", Name: "gate", Protected: true, CreatedAt: "2026-08-20T00:00:00Z"},
	} {
		if err := db.SaveEnvironment(ctx, e); err != nil {
			t.Fatalf("seed environment: %v", err)
		}
	}
	for name, spec := range map[string][2]string{
		"web-alpha": {"levelrail/web:2", "env_a"},
		"web-beta":  {"levelrail/web:1", "env_b"},
		"web-gate":  {"levelrail/web:5", "env_prod"},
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

func TestPromotionHistoryAndUndo(t *testing.T) {
	rt, db := newTestRouter(t)
	c := loginTestSession(t, rt, db)
	seedPromotionHistoryFixture(t, db)

	rec := bulkPromoteRequest(t, rt, c, http.MethodPost, "/api/v1/projects/proj_1/environments/promote", `{"from":"env_a","to":"env_b"}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("promote: status = %d; body = %s", rec.Code, rec.Body.String())
	}
	rec = bulkPromoteRequest(t, rt, c, http.MethodGet, "/api/v1/environments/env_b/promotions?limit=5", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list: status = %d; body = %s", rec.Code, rec.Body.String())
	}
	var list promotionListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list.Items) != 1 {
		t.Fatalf("list = %+v, err %v; want one promotion", list, err)
	}
	p := list.Items[0]
	if p.FromEnv != "env_a" || len(p.Apps) != 1 || p.Apps[0].FromImage != "levelrail/web:1" || p.Apps[0].ToImage != "levelrail/web:2" || p.Apps[0].Result != promotionResultPromoted {
		t.Fatalf("promotion = %+v, want env_a web-beta 1 -> 2", p)
	}

	path := "/api/v1/environments/env_b/promotions/" + p.ID + "/undo"
	rec = bulkPromoteRequest(t, rt, c, http.MethodPost, path, `{"dry_run":true}`)
	var plan promotionUndoResult
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &plan) != nil || len(plan.Apps) != 1 || plan.Apps[0].ToImage != "levelrail/web:1" {
		t.Fatalf("dry run: status = %d; body = %s", rec.Code, rec.Body.String())
	}
	if svc, _ := db.GetDesiredService(context.Background(), "web-beta"); svc.Image != "levelrail/web:2" {
		t.Fatalf("dry run changed the app: %+v", svc)
	}

	rec = bulkPromoteRequest(t, rt, c, http.MethodPost, path, `{}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("undo: status = %d; body = %s", rec.Code, rec.Body.String())
	}
	if svc, _ := db.GetDesiredService(context.Background(), "web-beta"); svc.Image != "levelrail/web:1" {
		t.Fatalf("undo must restore the previous image, got %+v", svc)
	}
	rec = bulkPromoteRequest(t, rt, c, http.MethodPost, path, `{}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "already undone") {
		t.Fatalf("double undo: status = %d; body = %s", rec.Code, rec.Body.String())
	}
}

func TestPromotionUndoProtectedRaisesApproval(t *testing.T) {
	rt, db := newTestRouter(t)
	c := loginTestSession(t, rt, db)
	seedPromotionHistoryFixture(t, db)
	ctx := context.Background()
	if err := db.SaveEnvironmentPromotion(ctx, store.EnvironmentPromotion{
		ID: "prm_1", ProjectID: "proj_1", FromEnvironmentID: "env_b", ToEnvironmentID: "env_prod", ActorName: "ops", CreatedAt: "2026-08-21T00:00:00Z",
		Apps: []store.PromotionApp{{App: "web-gate", FromImage: "levelrail/web:4", ToImage: "levelrail/web:5", Result: promotionResultPromoted}},
	}); err != nil {
		t.Fatalf("seed promotion: %v", err)
	}
	path := "/api/v1/environments/env_prod/promotions/prm_1/undo"
	if rec := bulkPromoteRequest(t, rt, c, http.MethodPost, path, `{}`); rec.Code != http.StatusConflict {
		t.Fatalf("unconfirmed protected undo: status = %d, want 409; body = %s", rec.Code, rec.Body.String())
	}
	rec := bulkPromoteRequest(t, rt, c, http.MethodPost, path, `{"confirm":true}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("protected undo: status = %d; body = %s", rec.Code, rec.Body.String())
	}
	var res promotionUndoResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.Pending != 1 || res.Restored != 0 || res.BatchID == "" {
		t.Fatalf("result = %+v, err %v; want one pending approval", res, err)
	}
	if svc, _ := db.GetDesiredService(ctx, "web-gate"); svc.Image != "levelrail/web:5" {
		t.Fatalf("a protected undo must not deploy before approval: %+v", svc)
	}
	if rec := bulkPromoteRequest(t, rt, c, http.MethodPost, path, `{"confirm":true}`); rec.Code != http.StatusConflict {
		t.Fatalf("second protected undo: status = %d, want 409 awaiting approval", rec.Code)
	}
}

func TestPromotionUndoSuperseded(t *testing.T) {
	rt, db := newTestRouter(t)
	c := loginTestSession(t, rt, db)
	seedPromotionHistoryFixture(t, db)
	if err := db.SaveEnvironmentPromotion(context.Background(), store.EnvironmentPromotion{
		ID: "prm_2", ProjectID: "proj_1", ToEnvironmentID: "env_b", CreatedAt: "2026-08-21T00:00:00Z",
		Apps: []store.PromotionApp{{App: "web-beta", FromImage: "levelrail/web:0", ToImage: "levelrail/web:9", Result: promotionResultPromoted}},
	}); err != nil {
		t.Fatalf("seed promotion: %v", err)
	}
	rec := bulkPromoteRequest(t, rt, c, http.MethodPost, "/api/v1/environments/env_b/promotions/prm_2/undo", `{}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "superseded") {
		t.Fatalf("superseded undo: status = %d; body = %s", rec.Code, rec.Body.String())
	}
}

func TestPromotionGatesRespectAppProtection(t *testing.T) {
	rt, db := newTestRouter(t)
	c := loginTestSession(t, rt, db)
	seedPromotionHistoryFixture(t, db)
	ctx := context.Background()
	if err := db.SaveEnvironmentPromotion(ctx, store.EnvironmentPromotion{
		ID: "prm_p", ProjectID: "proj_1", FromEnvironmentID: "env_a", ToEnvironmentID: "env_b", ActorName: "ops", CreatedAt: "2026-08-21T00:00:00Z",
		Apps: []store.PromotionApp{{App: "web-beta", FromImage: "levelrail/web:1", ToImage: "levelrail/web:1", Result: promotionResultPromoted}},
	}); err != nil {
		t.Fatalf("seed promotion: %v", err)
	}
	if err := db.SetAppProtection(ctx, "web-beta", "locked", "ops"); err != nil {
		t.Fatalf("protect app: %v", err)
	}
	t.Run("undo", func(t *testing.T) {
		rec := bulkPromoteRequest(t, rt, c, http.MethodPost, "/api/v1/environments/env_b/promotions/prm_p/undo", `{}`)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "protected") {
			t.Fatalf("undo: status = %d; body = %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("bulk promote", func(t *testing.T) {
		rec := bulkPromoteRequest(t, rt, c, http.MethodPost, "/api/v1/projects/proj_1/environments/promote", `{"from":"env_a","to":"env_b"}`)
		if !strings.Contains(rec.Body.String(), "protected") {
			t.Fatalf("promote: status = %d; body = %s", rec.Code, rec.Body.String())
		}
	})
	if svc, _ := db.GetDesiredService(ctx, "web-beta"); svc.Image != "levelrail/web:1" {
		t.Fatalf("protected app image changed: %+v", svc)
	}
}
