package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/store"
	"golang.org/x/crypto/bcrypt"
)

// TestMain enables every experimental feature so the rest of the package
// exercises the gated handlers; the gate tests below narrow it per case.
// It also opens and closes one throwaway SQLite database before m.Run():
// modernc.org/sqlite has a documented one-time global init race when many
// goroutines call sql.Open on a "sqlite" DSN for the first time
// concurrently, which this package's hundreds of t.Parallel openTestDB
// calls do; doing one single-threaded open here first avoids it.
func TestMain(m *testing.M) {
	experimental.Set(experimental.All()...)
	passwordHashCost = bcrypt.MinCost
	// No test may probe the real network for this machine's public address.
	_ = os.Setenv("APP_PUBLIC_IP_DETECT", "off")
	_ = os.Setenv("APP_DNS_PUBLIC_RESOLVERS", "off")
	// Fixtures are throwaway files, so skip fsync on every test write.
	_ = os.Setenv(store.EnvDBSynchronous, "OFF")
	warmupDir, err := os.MkdirTemp("", "levelrail-sqlite-warmup")
	if err != nil {
		panic("sqlite warmup: " + err.Error())
	}
	warmupDB, err := store.Open(context.Background(), filepath.Join(warmupDir, "warmup.db"))
	if err != nil {
		panic("sqlite warmup: " + err.Error())
	}
	_ = warmupDB.Close()
	_ = os.RemoveAll(warmupDir)
	code := m.Run()
	for _, dir := range testTempDirs {
		_ = os.RemoveAll(dir)
	}
	os.Exit(code)
}

func TestExperimentalGateMiddleware(t *testing.T) {
	tests := []struct {
		method, path string
		feature      experimental.Feature
	}{
		{http.MethodPost, "/api/v1/ai/sessions", experimental.AIChat},
		{http.MethodGet, "/api/v1/ai/sessions", experimental.AIChat},
		{http.MethodDelete, "/api/v1/ai/sessions/s1", experimental.AIChat},
		{http.MethodGet, "/api/v1/settings/ai-assistant", experimental.AIChat},
		{http.MethodGet, "/api/v1/models", experimental.AIModels},
		{http.MethodGet, "/api/v1/models/m1/keys", experimental.AIModels},
		{http.MethodGet, "/api/v1/loadbalancers", experimental.LoadBalancer},
		{http.MethodGet, "/api/v1/apps/web/loadbalancer/status", experimental.LoadBalancer},
		{http.MethodPost, "/api/v1/apply/plan", experimental.IaC},
		{http.MethodGet, "/api/v1/export", experimental.IaC},
		{http.MethodGet, "/api/v1/environments", experimental.GlobalEnvironments},
		{http.MethodPost, "/api/v1/environments", experimental.GlobalEnvironments},
		{http.MethodPut, "/api/v1/databases/pg/environment", experimental.GlobalEnvironments},
	}
	for _, tc := range tests {
		t.Run(tc.path, func(t *testing.T) {
			defer experimental.Set(experimental.All()...)
			next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
			h := experimentalGateMiddleware(next)

			experimental.Set()
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
			if rec.Code != http.StatusNotFound {
				t.Fatalf("off: status = %d", rec.Code)
			}
			var body experimentalError
			_ = json.Unmarshal(rec.Body.Bytes(), &body)
			if body.Code != ExperimentalDisabledCode || body.Feature != string(tc.feature) {
				t.Fatalf("body = %+v", body)
			}

			experimental.Set(tc.feature)
			rec = httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("on: status = %d", rec.Code)
			}
		})
	}
}

func TestExperimentalGateLeavesOtherRoutes(t *testing.T) {
	defer experimental.Set(experimental.All()...)
	experimental.Set()
	for _, p := range []string{"/api/v1/apps", "/api/v1/apps/web/deploys", "/api/v1/settings/cloudflare-dns", "/api/v1/brand"} {
		if f, gated := featureForPath(p); gated {
			t.Errorf("%s gated by %s", p, f)
		}
	}
}

// enableAllExperimental restores TestMain's state; experimental.Reset would
// fall back to the empty env default and break gated tests that run later.
func enableAllExperimental() { experimental.Set(experimental.All()...) }
