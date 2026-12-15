package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestMetricsScrape_RuntimeSettingTurnsEndpointOff(t *testing.T) {
	t.Parallel()
	rt, db, _ := newExportRouter(t)
	const plaintext = "scrape-fixture-token-value" //nolint:gosec // fake fixture
	if err := db.SaveAPIToken(context.Background(), store.APIToken{
		ID: "tok_scrape", Name: "prometheus-scrape", TokenHash: hashToken(plaintext), Abilities: []string{AbilityRead}, CreatedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	get := func() int {
		req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
		req.Header.Set("Authorization", "Bearer "+plaintext)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec.Code
	}
	if code := get(); code != http.StatusOK {
		t.Fatalf("enabled by default: status = %d, want 200", code)
	}
	if rt.runtimeSettings == nil {
		t.Skip("runtime settings are not wired in this router")
	}
	if _, err := rt.runtimeSettings.Set(context.Background(), runtimesettings.KeyMetricsScrapeEnabled, []byte(`false`), "test"); err != nil {
		t.Fatal(err)
	}
	if code := get(); code != http.StatusNotFound {
		t.Fatalf("disabled: status = %d, want 404", code)
	}
}

func TestMetricsScrape_IncludesReconcileLagAndQueue(t *testing.T) {
	t.Parallel()
	rt, db, _ := newExportRouter(t)
	const plaintext = "scrape-lag-fixture-token" //nolint:gosec // fake fixture
	if err := db.SaveAPIToken(context.Background(), store.APIToken{
		ID: "tok_lag", Name: "prometheus-lag", TokenHash: hashToken(plaintext), Abilities: []string{AbilityRead}, CreatedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	rt.SetControlPlaneProbe(ControlPlaneProbe{
		Lag: func() map[string]time.Duration {
			return map[string]time.Duration{"app": 42 * time.Second}
		},
		Reconcile: func() reconcile.Stats {
			return reconcile.Stats{Queue: &reconcile.QueueStats{
				Workers: 4, Depth: 7, InFlight: 2, OldestWait: 9 * time.Second, SlowPath: 1, ShedTotal: 3,
				Kinds: []reconcile.KindStats{{Kind: "app", Depth: 7, InFlight: 2, OldestWait: 9 * time.Second}},
			}}
		},
	})
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.Header.Set("Authorization", "Bearer "+plaintext)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`reconcile_controller_lag_seconds{reconciler="app"} 42`,
		"reconcile_queue_depth 7\n",
		"reconcile_queue_in_flight 2\n",
		"reconcile_queue_oldest_wait_seconds 9\n",
		"reconcile_queue_shed_total 3\n",
		`reconcile_queue_kind_depth{kind="app"} 7`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("%q missing from scrape:\n%s", want, body)
		}
	}
}
