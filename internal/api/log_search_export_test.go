package api

import (
	"context"
	"encoding/csv"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

func TestHandleExportAllLogs_ScopeAndMasking(t *testing.T) {
	rt, db, tdb := newTestRouterWithTelemetry(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	for _, n := range []string{"web", "api"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: n, Image: "img:1", Port: 80}); err != nil {
			t.Fatal(err)
		}
		if err := tdb.WriteLogBatch(ctx, []telemetry.LogEntry{{ResourceID: "service:" + n, Stream: "stdout", Timestamp: now, Message: "=cmd " + n + " password=hunter2"}}); err != nil {
			t.Fatal(err)
		}
	}
	tok := seedMatrixToken(t, db, "scoped-tok", []string{AbilityRead})
	attachTestPolicy(t, db, "deny-api", "Deny", "*", "app:api", store.PrincipalTypeToken, "scoped-tok")

	url := "/api/v1/logs/search/export?app=api&app=web&from=" + now.Add(-time.Hour).Format(time.RFC3339) + "&to=" + now.Add(time.Minute).Format(time.RFC3339)
	req := httptest.NewRequest(http.MethodGet, url, nil)
	bearer(tok)(req)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "hunter2") {
		t.Fatalf("export leaks the secret: %s", rec.Body.String())
	}
	records, err := csv.NewReader(rec.Body).ReadAll()
	if err != nil {
		t.Fatalf("parse csv: %v", err)
	}
	if len(records) != 2 || records[1][1] != "web" || !strings.HasPrefix(records[1][5], "'=cmd") {
		t.Fatalf("records = %v, want header and one quoted web row", records)
	}
}

func TestEncodeLogExport_CutsAtByteCapOnWholeRows(t *testing.T) {
	lines := []logExportLine{
		{App: "web", Source: logSourceApp, Message: "first"},
		{App: "web", Source: logSourceApp, Message: strings.Repeat("x", 500)},
	}
	for _, format := range []string{logExportCSV, logExportNDJSON, logExportText} {
		body, rows, err := encodeLogExport(format, lines, 300)
		if err != nil {
			t.Fatalf("%s: %v", format, err)
		}
		if rows != 1 || len(body) > 300 || !strings.HasSuffix(string(body), "\n") {
			t.Errorf("%s: rows=%d len=%d", format, rows, len(body))
		}
	}
}

func TestHandleExportAllLogs_RejectsUnknownFormat(t *testing.T) {
	rt, db, _ := newTestRouterWithTelemetry(t)
	cookie := loginTestSession(t, rt, db)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/logs/search/export?format=xlsx", ""))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}
