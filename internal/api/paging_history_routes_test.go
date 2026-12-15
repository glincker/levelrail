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
