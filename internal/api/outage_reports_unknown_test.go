package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/outage"
	"github.com/glincker/levelrail/internal/store"
)

func TestGetOutageFlagsUnreadableAppList(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.outages = &outage.Watcher{Store: db}
	o := store.Outage{ID: "o1", Kind: outage.KindReboot, StartedAt: "2026-01-01T00:00:00Z", EndedAt: "2026-01-01T00:05:00Z", RunningBefore: "{broken"}
	if err := db.SaveOutage(context.Background(), o, 10); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/outages/o1", nil)
	req.SetPathValue("id", "o1")
	w := httptest.NewRecorder()
	rt.handleGetOutage(w, req)
	var res outageReportResource
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &res) != nil || !res.AppsUnknown {
		t.Fatalf("code=%d body=%s", w.Code, w.Body)
	}
}
