package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/cloudflaretunnel"
	"github.com/glincker/levelrail/internal/store"
)

func TestTunnelAttention_OnlyWhileEnabledAndDown(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	admin := loginTestSession(t, f.rt, f.db)
	tests := []struct {
		name    string
		enabled bool
		status  reconcile.ConditionStatus
		want    bool
	}{
		{"down", true, reconcile.ConditionFalse, true},
		{"connected", true, reconcile.ConditionTrue, false},
		{"turned off", false, reconcile.ConditionFalse, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := f.db.UpdateCloudflareTunnelSettings(ctx, store.CloudflareTunnelSettings{Enabled: tt.enabled}); err != nil {
				t.Fatal(err)
			}
			cond := reconcile.Condition{Type: reconcile.ConditionTypeReady, Status: tt.status, Reason: "ContainerExited", Message: "connector exited"}
			if err := f.db.UpsertConditions(ctx, cloudflaretunnel.ControllerName, []reconcile.Condition{cond}); err != nil {
				t.Fatal(err)
			}
			rec := httptest.NewRecorder()
			f.rt.Handler().ServeHTTP(rec, authedRequest(t, admin, http.MethodGet, "/api/v1/attention/feed", ""))
			if rec.Code != http.StatusOK {
				t.Fatalf("feed = %d: %s", rec.Code, rec.Body.String())
			}
			if got := strings.Contains(rec.Body.String(), kindTunnelDown); got != tt.want {
				t.Fatalf("listed = %v, want %v: %s", got, tt.want, rec.Body.String())
			}
		})
	}
}
