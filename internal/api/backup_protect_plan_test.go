package api

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func protectStatuses(items []backupProtectItem) map[string]int {
	out := map[string]int{}
	for _, it := range items {
		out[it.Action+":"+it.Status]++
	}
	return out
}

func TestBackupProtectPlan_FromReadiness(t *testing.T) {
	rt, db, cookie := newCoverageRouter(t, &fakeBackupProtection{}, &fakeOrphanedVolumeManager{})
	seedDatabaseForCoverage(t, db, "pg")
	seedServiceWithVolume(t, db)
	const path = "/api/v1/backups/protect/plan"

	var plan backupProtectReport
	_ = json.Unmarshal(do(t, rt, cookie, http.MethodGet, path, "").Body.Bytes(), &plan)
	if plan.Target != nil || len(plan.Items) == 0 || protectStatuses(plan.Items)["schedule:gap"] != len(plan.Items) || plan.Gaps[0].Code != protectGapNoTarget {
		t.Fatalf("plan without target = %+v", plan)
	}
	saveProtectTarget(t, db, "bt_local", store.LocalEndpointScheme)
	_ = json.Unmarshal(do(t, rt, cookie, http.MethodGet, path, "").Body.Bytes(), &plan)
	if protectStatuses(plan.Items)["schedule:planned"] != len(plan.Items) || plan.Gaps[0].Code != protectGapNoOffBoxTarget {
		t.Fatalf("plan with local target = %+v", plan)
	}
	// A browser asks for gzip, which must not reach the internal target listing.
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Accept-Encoding", "gzip")
	req.AddCookie(cookie)
	zipped := httptest.NewRecorder()
	rt.Handler().ServeHTTP(zipped, req)
	body := io.Reader(zipped.Body)
	if zipped.Header().Get("Content-Encoding") == "gzip" {
		zr, err := gzip.NewReader(zipped.Body)
		if err != nil {
			t.Fatalf("gzip reply: %v", err)
		}
		body = zr
	}
	plan = backupProtectReport{}
	if err := json.NewDecoder(body).Decode(&plan); err != nil || protectStatuses(plan.Items)["schedule:planned"] != len(plan.Items) {
		t.Fatalf("plan for a gzip client = %+v, %v", plan, err)
	}
	if rec := do(t, rt, cookie, http.MethodGet, path+"?schedule=nope", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad schedule = %d", rec.Code)
	}
	for _, it := range plan.Items {
		if cfg, err := db.GetServiceVolumeBackupSchedule(context.Background(), "web", "data"); err == nil && cfg.BackupSchedule != "" {
			t.Fatalf("plan scheduled %s/%s", it.AppName, it.Name)
		}
	}
}

func TestReadinessProtectItems(t *testing.T) {
	row := readinessRow{Kind: store.BackupResourceKindDatabase, Name: "d", latestBackupID: "b1", Reasons: []readinessReason{{Code: "no_schedule"}, {Code: "never_verified"}, {Code: "no_off_box"}}}
	items, gaps := readinessProtectItems(row)
	if len(items) != 2 || items[0].Action != protectActionSchedule || items[1].BackupID != "b1" || len(gaps) != 1 || gaps[0].Code != "no_off_box" {
		t.Fatalf("items = %+v, gaps = %+v", items, gaps)
	}
}
