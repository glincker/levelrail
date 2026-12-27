package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestPromotionHistoryKeepsFailureReasons(t *testing.T) {
	rt, db := newTestRouter(t)
	c := loginTestSession(t, rt, db)
	seedPromotionHistoryFixture(t, db)
	ctx := context.Background()
	for name, spec := range map[string][2]string{
		"api-alpha": {"levelrail/api:2", "env_a"},
		"api-beta":  {"levelrail/api:1", "env_b"},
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
	if err := db.SetAppProtection(ctx, "api-beta", "frozen for audit", "ops"); err != nil {
		t.Fatalf("protect: %v", err)
	}

	rec := bulkPromoteRequest(t, rt, c, http.MethodPost, "/api/v1/projects/proj_1/environments/promote", `{"from":"env_a","to":"env_b"}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("promote: status = %d; body = %s", rec.Code, rec.Body.String())
	}
	rec = bulkPromoteRequest(t, rt, c, http.MethodGet, "/api/v1/environments/env_b/promotions", "")
	var list promotionListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list.Items) != 1 {
		t.Fatalf("list: %s, err %v; want one promotion", rec.Body.String(), err)
	}
	p := list.Items[0]
	got := map[string]string{}
	for _, a := range p.Apps {
		got[a.App] = a.Result + " " + a.Reason
	}
	if len(got) != 2 || got["web-beta"] != promotionResultPromoted+" " || got["api-beta"] != promotionResultBlocked+" app is protected: frozen for audit" {
		t.Fatalf("apps = %+v, want web-beta promoted and api-beta blocked with its reason", p.Apps)
	}

	rec = bulkPromoteRequest(t, rt, c, http.MethodPost, "/api/v1/environments/env_b/promotions/"+p.ID+"/undo", `{"dry_run":true}`)
	var plan promotionUndoResult
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &plan) != nil || len(plan.Apps) != 1 || plan.Apps[0].App != "web-beta" {
		t.Fatalf("undo plan must skip the blocked app: %d %s", rec.Code, rec.Body.String())
	}
}
