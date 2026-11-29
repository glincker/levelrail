package api

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

func TestAddonsInstallRoutesGate(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		db := openTestDB(t)
		rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db)
		rt.dataDir = t.TempDir()
		env := map[string]string{}
		if enabled {
			env["APP_ADDONS_ENABLED"] = "true"
		}
		rt.runtimeSettings = runtimesettings.New(db, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
		ro := seedMatrixToken(t, db, "addons-ro", []string{AbilityRead})
		root := seedMatrixToken(t, db, "addons-root", []string{AbilityRoot})
		do := func(method, path, tok, body string) int {
			req := httptest.NewRequest(method, path, strings.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+tok)
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, req)
			return rec.Code
		}
		if !enabled {
			for _, p := range [][2]string{{http.MethodGet, "/api/v1/addons/index"}, {http.MethodPost, "/api/v1/addons/refresh"}, {http.MethodDelete, "/api/v1/addons/lang-de"}} {
				if c := do(p[0], p[1], root, ""); c != http.StatusNotFound {
					t.Fatalf("%s %s disabled: %d", p[0], p[1], c)
				}
			}
			continue
		}
		if c := do(http.MethodPost, "/api/v1/addons/refresh", ro, ""); c != http.StatusForbidden {
			t.Fatalf("read token refresh: %d", c)
		}
		if c := do(http.MethodGet, "/api/v1/addons/index", ro, ""); c != http.StatusOK {
			t.Fatalf("index: %d", c)
		}
		if c := do(http.MethodPost, "/api/v1/addons/refresh", root, ""); c != http.StatusBadRequest {
			t.Fatalf("no index url: %d", c)
		}
		if c := do(http.MethodPost, "/api/v1/addons/install", root, `{"id":"lang-de","version":"1.0.0"}`); c != http.StatusConflict {
			t.Fatalf("no index yet: %d", c)
		}
		if c := do(http.MethodDelete, "/api/v1/addons/lang-de", root, ""); c != http.StatusNotFound {
			t.Fatalf("remove missing: %d", c)
		}
	}
}
