package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

func TestPromoteSoakGate(t *testing.T) {
	t.Setenv("APP_PROMOTE_MIN_HEALTHY_DURATION", "1h")
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedPromotionFixture(t, db)
	ctx := context.Background()
	if err := db.UpsertConditions(ctx, applicationControllerName("web-staging"), []reconcile.Condition{{Type: "Ready", Status: reconcile.ConditionTrue}}); err != nil {
		t.Fatalf("seed conditions: %v", err)
	}

	got, err := EvaluatePromoteSoak(ctx, db, "web-staging", time.Hour, time.Now().Add(20*time.Minute))
	if err != nil || !got.Healthy || got.RemainingSeconds <= 0 || got.RemainingSeconds > 2400 {
		t.Fatalf("partway = %+v, %v", got, err)
	}
	if got, err = EvaluatePromoteSoak(ctx, db, "web-staging", time.Hour, time.Now().Add(2*time.Hour)); err != nil || got.RemainingSeconds != 0 {
		t.Fatalf("passed = %+v, %v", got, err)
	}

	promote := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web-staging/promote", body))
		return rec
	}
	rec := promote(`{"to":"env_prod","confirm":true,"force":true}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), promoteSoakCode) || !strings.Contains(rec.Body.String(), "remaining_seconds") {
		t.Fatalf("refusal = %d %s", rec.Code, rec.Body.String())
	}
	if rec = promote(`{"to":"env_prod","confirm":true,"override_soak":true}`); rec.Code != http.StatusAccepted {
		t.Fatalf("override = %d %s", rec.Code, rec.Body.String())
	}
	entries, err := db.ListAuditEntries(ctx, 50, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatalf("audit: %v", err)
	}
	for _, e := range entries {
		if e.Action == promoteSoakOverrideAction {
			return
		}
	}
	t.Errorf("no %s audit entry", promoteSoakOverrideAction)
}
