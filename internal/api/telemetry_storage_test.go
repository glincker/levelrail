package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

func TestTelemetryStorageRoutes(t *testing.T) {
	ctx := context.Background()
	tel, err := telemetry.Open(ctx, filepath.Join(t.TempDir(), "telemetry.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Close() })
	lines := make([]telemetry.LogEntry, 3000)
	for i := range lines {
		lines[i] = telemetry.LogEntry{ResourceID: "service:web", Stream: "stdout", Timestamp: time.Now().Add(-time.Hour), Message: strings.Repeat("noise ", 60)}
	}
	if err := tel.WriteLogBatch(ctx, lines); err != nil {
		t.Fatal(err)
	}
	db := openTestDB(t)
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithTelemetryStorageStore(tel))
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)
	do := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		return rec
	}
	setting := func(key, value string) {
		if _, err := rt.RuntimeSettings().Set(ctx, key, []byte(value), "test"); err != nil {
			t.Fatalf("set %s: %v", key, err)
		}
	}
	setting(runtimesettings.KeyTelemetryBudgetFloorMB, "0")
	const base = "/api/v1/system/telemetry/storage"
	if rec := do(http.MethodGet, base, ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"source":"logs"`) {
		t.Fatalf("get = %d %s", rec.Code, rec.Body)
	}
	if rec := do(http.MethodPost, base+"/preview", `{"budget_mb":5}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("tiny preview = %d", rec.Code)
	}
	setting(runtimesettings.KeyTelemetryBudgetMB, "64")
	if rec := do(http.MethodPost, base+"/preview", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"cuts":[]`) {
		t.Fatalf("within budget preview = %d %s", rec.Code, rec.Body)
	}
	if rec := do(http.MethodPost, base+"/reclaim", ""); rec.Code != http.StatusConflict {
		t.Fatalf("reclaim while warn only = %d %s", rec.Code, rec.Body)
	}
	if got := rt.doctorCheckTelemetryBudget(ctx); got.Status != doctorStatusOK {
		t.Fatalf("doctor = %+v", got)
	}
	setting(runtimesettings.KeyTelemetryBudgetEnforce, "true")
	if rec := do(http.MethodPost, base+"/reclaim", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"done":true`) {
		t.Fatalf("reclaim = %d %s", rec.Code, rec.Body)
	}
	entries, err := db.ListAuditEntries(ctx, 50, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(entries, func(e store.AuditEntry) bool {
		return e.Action == AuditActionTelemetryReclaim && e.ActorID != "" && strings.Contains(e.Detail, `"bytes_removed":`)
	}) {
		t.Errorf("no reclaim audit entry: %+v", entries)
	}
}

func TestTelemetryCutsNameOnlyVisibleApps(t *testing.T) {
	got := telemetryCuts([]telemetry.BudgetCut{{Source: "logs", ResourceIDs: []string{"database:main", "service:secret", "service:web"}}},
		func(app string) bool { return app == "web" })
	if len(got) != 1 || len(got[0].Apps) != 1 || got[0].Apps[0] != "web" {
		t.Fatalf("cuts = %+v", got)
	}
}
