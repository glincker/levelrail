package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestBackupTargetMoveNeedsProbeAndPlanHash(t *testing.T) {
	tester := &fakeBackupTargetTester{}
	rt, db := newTestRouterWithBackupTargetTest(t, nil, tester)
	ctx := context.Background()
	old := seedBackupTargetForAPI(t, db)
	if err := db.SaveBackupTarget(ctx, store.BackupTarget{ID: "bkt_new", Name: "new", Provider: store.BackupProviderAWS, Bucket: "new", CreatedAt: old.CreatedAt}); err != nil {
		t.Fatal(err)
	}
	seedServiceWithVolume(t, db)
	if err := db.SetServiceVolumeBackupSchedule(ctx, "web", "data", old.ID, "0 3 * * *", 7, 0, ""); err != nil {
		t.Fatal(err)
	}
	cookie := loginTestSession(t, rt, db)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/backup-targets/{id}/move", rt.requireAbility(AbilityRoot, rt.handleMoveBackupTarget))
	post := func(body string) (int, moveBackupTargetResponse) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/backup-targets/"+old.ID+"/move", body))
		var out moveBackupTargetResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}

	code, plan := post(`{"to":"bkt_new","dry_run":true}`)
	if code != http.StatusOK || len(plan.Volumes) != 1 || plan.PlanHash == "" {
		t.Fatalf("plan = %d %+v", code, plan)
	}
	if code, _ := post(`{"to":"bkt_new","plan_hash":"wrong"}`); code != http.StatusConflict {
		t.Fatalf("stale = %d", code)
	}
	apply := `{"to":"bkt_new","plan_hash":"` + plan.PlanHash + `"}`
	tester.err = errors.New("down")
	if code, _ := post(apply); code != http.StatusBadGateway {
		t.Fatalf("failed probe = %d", code)
	}
	tester.err = nil
	if code, _ := post(apply); code != http.StatusOK {
		t.Fatalf("apply = %d", code)
	}
	cfg, err := db.GetServiceVolumeBackupSchedule(ctx, "web", "data")
	if err != nil || cfg.BackupTargetID != "bkt_new" {
		t.Fatalf("volume = %+v %v", cfg, err)
	}
}
