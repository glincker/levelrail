package api

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

const (
	csvImportPath = "/api/v1/databases/main/tables/public/users/rows/import"
	csvImportBody = `"csv":"id,name\n1,cell-private\n"`
)

func TestImportDatabaseCSV_ReviewAndApply(t *testing.T) {
	rt, db, fake := newViewerTestRouter(t, store.EnginePostgres)
	var logs bytes.Buffer
	rt.logger = slog.New(slog.NewTextHandler(&logs, nil))
	cookie := loginTestSession(t, rt, db)

	rec := viewerDo(t, rt, cookie, http.MethodPost, csvImportPath, `{`+csvImportBody+`}`)
	if rec.Code != http.StatusBadRequest || fake.calls != 0 {
		t.Fatalf("without confirm: status = %d, calls = %d", rec.Code, fake.calls)
	}

	fake.out = rowEditMeta
	rec = viewerDo(t, rt, cookie, http.MethodPost, csvImportPath, `{"dry_run":true,`+csvImportBody+`}`)
	var got databaseCSVImportResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("review: status = %d, body = %s, err = %v", rec.Code, rec.Body.String(), err)
	}
	if got.Applied || got.Rows != 1 || got.Columns["name"] != "name" || len(got.Sample) != 1 || strings.Contains(fake.stdin, "INSERT") {
		t.Errorf("review = %+v, stdin = %s", got, fake.stdin)
	}

	// The canned table description is no count, so the import applies without one.
	rec = viewerDo(t, rt, cookie, http.MethodPost, csvImportPath, `{"confirm":"main",`+csvImportBody+`}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"applied":true`) || strings.Contains(rec.Body.String(), "inserted") {
		t.Fatalf("apply: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(fake.stdin, "INSERT INTO") {
		t.Errorf("stdin = %s", fake.stdin)
	}

	entries, err := db.ListAuditEntries(context.Background(), 50, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	trail, _ := json.Marshal(entries)
	if strings.Count(string(trail), csvImportPath+"#") != 1 {
		t.Errorf("want one statement audit row, trail = %s", trail)
	}
	if strings.Contains(string(trail)+logs.String(), "cell-private") {
		t.Error("a cell value reached the audit trail or the log")
	}
}

func TestImportDatabaseCSV_ReadTokenForbiddenAndSizeCapped(t *testing.T) {
	rt, db, fake := newViewerTestRouter(t, store.EnginePostgres)
	cookie := loginTestSession(t, rt, db)
	plain := seedMatrixToken(t, db, "csv-reader", []string{AbilityRead, AbilityReadSensitive, AbilityWrite})
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodPost, csvImportPath, `{"dry_run":true,`+csvImportBody+`}`, plain))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("read token: status = %d", rec.Code)
	}
	t.Setenv("APP_DB_CSV_IMPORT_MAX_BYTES", "8")
	rec = viewerDo(t, rt, cookie, http.MethodPost, csvImportPath, `{"dry_run":true,`+csvImportBody+`}`)
	if rec.Code != http.StatusRequestEntityTooLarge || fake.calls != 0 {
		t.Fatalf("too large: status = %d, calls = %d", rec.Code, fake.calls)
	}
}

func TestImportDatabaseCSV_NothingMatchedIsAuditedAsRefused(t *testing.T) {
	rt, db, fake := newViewerTestRouter(t, store.EnginePostgres)
	cookie := loginTestSession(t, rt, db)
	fake.out = rowEditMeta
	rec := viewerDo(t, rt, cookie, http.MethodPost, csvImportPath, `{"confirm":"main","csv":"other\n1\n"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	entries, err := db.ListAuditEntries(context.Background(), 50, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range entries {
		if strings.HasPrefix(e.Path, csvImportPath+"#") {
			found = true
			if e.StatusCode != http.StatusBadRequest {
				t.Errorf("audited status = %d, want 400", e.StatusCode)
			}
		}
	}
	if !found {
		t.Error("the refused import left no statement audit row")
	}
}
