package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestPlatformReceipt(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:v1", Port: 80}); err != nil {
		t.Fatalf("save: %v", err)
	}
	if err := db.AddAppEvent(ctx, store.AppEvent{AppName: "web", Kind: store.AppEventSelfHeal, Detail: "liveness_failed: probe", CreatedAt: time.Now().Add(-time.Hour)}); err != nil {
		t.Fatalf("event: %v", err)
	}
	plain := seedMatrixToken(t, db, "tok_receipt", []string{AbilityRoot})
	mux := http.NewServeMux()
	rt.registerPlatformReceiptRoutes(mux)
	ask := func(query string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/platform-receipt"+query, nil)
		req.Header.Set("Authorization", "Bearer "+plain)
		mux.ServeHTTP(rec, req)
		return rec
	}
	if got := ask("?days=31").Code; got != http.StatusBadRequest {
		t.Errorf("days=31 status = %d", got)
	}
	var out platformReceiptResource
	if err := json.Unmarshal(ask("").Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.UnhealthyRestarts != (receiptCount{Status: "measured", Count: 1}) {
		t.Errorf("unhealthy restarts = %+v", out.UnhealthyRestarts)
	}
	if out.RequestsServedOnWake.Status != "not_measured" {
		t.Errorf("requests served = %+v", out.RequestsServedOnWake)
	}
}
