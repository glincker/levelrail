package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestVolumeRestoreHistoryPagesToEnd(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedServiceWithVolume(t, db)
	target := seedBackupTargetForAPI(t, db)
	if err := db.StartBackupHistory(context.Background(), store.BackupHistory{
		ID: "bkh_1", ResourceKind: store.BackupResourceKindVolume, ServiceName: "web", VolumeName: "data",
		TargetID: target.ID, ObjectKey: "volumes/web/data/1.tar", StartedAt: "2026-08-14T00:00:00Z",
	}); err != nil {
		t.Fatalf("seed backup history: %v", err)
	}
	for i := range 5 {
		if err := db.StartRestoreHistory(context.Background(), store.RestoreHistory{
			ID: fmt.Sprintf("rsh_%d", i), ResourceKind: store.BackupResourceKindVolume, ServiceName: "web", VolumeName: "data",
			BackupHistoryID: "bkh_1", StartedAt: fmt.Sprintf("2026-08-14T00:0%d:00Z", i),
		}); err != nil {
			t.Fatalf("seed restore history: %v", err)
		}
	}

	seen := map[string]bool{}
	for offset := 0; offset < 5; offset += 2 {
		rec := httptest.NewRecorder()
		path := fmt.Sprintf("/api/v1/apps/web/volumes/data/restores?limit=2&offset=%d", offset)
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, path, ""))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("X-Total-Count"); got != "5" {
			t.Fatalf("X-Total-Count = %q, want 5", got)
		}
		var page []restoreHistoryResource
		if err := json.NewDecoder(rec.Body).Decode(&page); err != nil {
			t.Fatalf("decode: %v", err)
		}
		for _, h := range page {
			seen[h.ID] = true
		}
	}
	if len(seen) != 5 {
		t.Fatalf("walked %d rows, want 5", len(seen))
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/volumes/data/restores", ""))
	var all []restoreHistoryResource
	if err := json.NewDecoder(rec.Body).Decode(&all); err != nil || len(all) != 5 {
		t.Fatalf("default page = %d rows (err %v), want 5 under the cap", len(all), err)
	}
}

// Clone-restore histories grow one row per attempt; one table checks the default page, an explicit
// limit and the ceiling clamp on both kinds, each on its own router and database.
func TestPagingCloneRestoreHistoryRoutes(t *testing.T) {
	t.Parallel()
	rows := defaultListMaxLimit + 3
	seeds := map[string]func(t *testing.T, db *store.DB){
		"volume": func(t *testing.T, db *store.DB) {
			seedServiceWithVolume(t, db)
			backup := seedSucceededVolumeBackupForCloneRestore(t, db, "data")
			for i := range rows {
				if err := db.StartVolumeCloneRestore(context.Background(), store.VolumeCloneRestore{
					ID: fmt.Sprintf("vcr_%d", i), SourceServiceName: "web", SourceVolumeName: "data",
					NewVolumeName: fmt.Sprintf("data-%d", i), BackupHistoryID: backup.ID, StartedAt: "2026-08-14T02:00:00Z",
				}); err != nil {
					t.Fatalf("seed volume clone restore: %v", err)
				}
			}
		},
		"database": func(t *testing.T, db *store.DB) {
			if err := db.SaveDesiredDatabase(context.Background(), store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}); err != nil {
				t.Fatalf("seed database: %v", err)
			}
			backup := seedSucceededBackupForCloneRestore(t, db, "main")
			for i := range rows {
				if err := db.StartCloneRestore(context.Background(), store.CloneRestore{
					ID: fmt.Sprintf("clr_%d", i), SourceDatabaseName: "main", NewDatabaseName: fmt.Sprintf("main-%d", i),
					BackupHistoryID: backup.ID, StartedAt: "2026-08-14T02:00:00Z",
				}); err != nil {
					t.Fatalf("seed clone restore: %v", err)
				}
			}
		},
	}
	paths := map[string]string{
		"volume":   "/api/v1/apps/web/volumes/data/clone-restores",
		"database": "/api/v1/databases/main/clone-restores",
	}
	cases := []struct {
		name, query string
		want        int
	}{
		{"default page", "", defaultListMaxLimit},
		{"explicit limit", "?limit=2", 2},
		{"clamped", "?limit=999999", defaultListMaxLimit},
	}
	for kind, seed := range seeds {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			rt, db := newTestRouter(t)
			cookie := loginTestSession(t, rt, db)
			seed(t, db)
			for _, tc := range cases {
				rec := httptest.NewRecorder()
				rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, paths[kind]+tc.query, ""))
				if rec.Code != http.StatusOK {
					t.Fatalf("%s: status = %d, body = %s", tc.name, rec.Code, rec.Body.String())
				}
				if got := rec.Header().Get("X-Total-Count"); got != fmt.Sprint(rows) {
					t.Fatalf("%s: X-Total-Count = %q, want %d", tc.name, got, rows)
				}
				var page []json.RawMessage
				if err := json.NewDecoder(rec.Body).Decode(&page); err != nil {
					t.Fatalf("%s: decode: %v", tc.name, err)
				}
				if len(page) != tc.want {
					t.Fatalf("%s: got %d rows, want %d", tc.name, len(page), tc.want)
				}
			}
		})
	}
}
