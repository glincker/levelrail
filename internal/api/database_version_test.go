package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestCheckVersionChange(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		engine       string
		from, to     string
		wantErrMatch string
	}{
		{"postgres minor", store.EnginePostgres, "16", "16.4", ""},
		{"postgres same", store.EnginePostgres, "16.4", "16.4", ""},
		{"postgres major refused", store.EnginePostgres, "16", "17", "major version"},
		{"mysql major refused", store.EngineMySQL, "8.0", "9.0", "major version"},
		{"mariadb patch", store.EngineMariaDB, "11.4", "11.4.2", ""},
		{"redis upgrade allowed", store.EngineRedis, "7", "8", ""},
		{"redis downgrade refused", store.EngineRedis, "8", "7", "downgrading"},
		{"latest cannot be compared", store.EnginePostgres, "latest", "16", "cannot compare"},
		{"bad tag", store.EnginePostgres, "16", "16 4;rm", "image tag"},
		{"empty", store.EnginePostgres, "16", "", "image tag"},
		{"pgvector same", store.EnginePostgres, "17-pgvector", "17-pgvector", ""},
		{"plain to pgvector refused", store.EnginePostgres, "17", "17-pgvector", "plain and pgvector"},
		{"pgvector to plain refused", store.EnginePostgres, "17-pgvector", "17", "plain and pgvector"},
		{"pgvector major refused", store.EnginePostgres, "16-pgvector", "17-pgvector", "major version"},
		{"debian to alpine refused", store.EnginePostgres, "17", "17-alpine", "Alpine"},
		{"alpine to debian refused", store.EnginePostgres, "17-alpine", "17.4", "Alpine"},
		{"alpine patch", store.EnginePostgres, "17-alpine", "17.4-alpine", ""},
		{"malformed variant", store.EnginePostgres, "16", "16.4-pgvector", "not a valid pgvector"},
		{"variant on mysql", store.EngineMySQL, "8", "16-pgvector", "only available for the postgres"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := checkVersionChange(tt.engine, tt.from, tt.to)
			if tt.wantErrMatch == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErrMatch) {
				t.Fatalf("error = %v, want it to contain %q", err, tt.wantErrMatch)
			}
		})
	}
}

func TestHandleSetDatabaseVersion(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredDatabase(context.Background(), store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	do := func(path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, path, body))
		return rec
	}

	if rec := do("/api/v1/databases/main/version", `{"version":"17"}`); rec.Code != http.StatusConflict {
		t.Fatalf("major change status = %d, want 409, body = %s", rec.Code, rec.Body.String())
	}
	if rec := do("/api/v1/databases/ghost/version", `{"version":"16.4"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("missing database status = %d, want 404", rec.Code)
	}
	if rec := do("/api/v1/databases/main/version", `{"version":"16.4"}`); rec.Code != http.StatusOK {
		t.Fatalf("minor change status = %d, want 200, body = %s", rec.Code, rec.Body.String())
	}
	got, err := db.GetDesiredDatabase(context.Background(), "main")
	if err != nil || got.Version != "16.4" {
		t.Fatalf("stored version = %v (err %v), want 16.4", got, err)
	}
}

func TestDatabaseChangesRefusedWhileAPatchUpgradeRuns(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedSuspendedDatabase(t, db, "main")
	if err := db.UpdateDatabaseNode(t.Context(), "main", "node_1"); err != nil {
		t.Fatal(err)
	}
	run := store.DBUpgradeRun{ID: "dbu_1", DatabaseName: "main", Engine: store.EnginePostgres, FromVersion: "16", ToVersion: "16.4", Kind: "patch",
		Source: store.DBUpgradeSourceManual, State: store.DBUpgradeStateUpgrading, NodeID: "node_1", CreatedAt: "2026-10-10T00:00:00Z"}
	if err := db.CreateDBUpgradeRun(t.Context(), run); err != nil {
		t.Fatal(err)
	}
	calls := []struct{ method, path, body string }{
		{http.MethodPost, "start", ""},
		{http.MethodPut, "version", `{"version":"16.5"}`},
		{http.MethodPut, "node", `{"node_id":""}`},
	}
	check := func(want int) {
		t.Helper()
		for _, c := range calls {
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, c.method, "/api/v1/databases/main/"+c.path, c.body))
			if rec.Code != want || (want == http.StatusConflict && !strings.Contains(rec.Body.String(), databaseUpgradingMessage)) {
				t.Errorf("%s = %d %s, want %d", c.path, rec.Code, rec.Body.String(), want)
			}
		}
	}
	check(http.StatusConflict)
	if d, err := db.GetDesiredDatabase(t.Context(), "main"); err != nil || !d.Suspended || d.Version != "16" || d.NodeID != "node_1" {
		t.Fatalf("database = %+v, %v, want it unchanged", d, err)
	}
	run.State = store.DBUpgradeStateSucceeded
	if err := db.UpdateDBUpgradeRun(t.Context(), run); err != nil {
		t.Fatal(err)
	}
	check(http.StatusOK)
}
