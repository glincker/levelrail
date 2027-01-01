package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

func TestAppResourceUsageIncludeDatabases(t *testing.T) {
	t.Parallel()
	rt, db, tdb := newTestRouterWithTelemetry(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"main", "secret"} {
		if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: n, Engine: store.EnginePostgres, Version: "16"}); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	if err := tdb.WriteSamples(ctx, []telemetry.Sample{
		{ResourceID: "database:main", Metric: "memory_usage_bytes", Timestamp: now, Value: 1024},
		{ResourceID: "database:secret", Metric: "memory_usage_bytes", Timestamp: now, Value: 2048},
	}); err != nil {
		t.Fatal(err)
	}
	rows := func(cookie *http.Cookie, path string) []string {
		var out []string
		for _, u := range dashScopeGet[[]appResourceUsageResource](t, rt, cookie, path) {
			out = append(out, u.Kind+"/"+u.Name)
		}
		return out
	}
	const path = "/api/v1/apps/resource-usage"

	if got := rows(cookie, path); !slices.Equal(got, []string{"/web"}) {
		t.Errorf("default = %v, want apps only without a kind", got)
	}
	if got := rows(cookie, path+"?include=databases"); !slices.Equal(got, []string{"app/web", "database/main", "database/secret"}) {
		t.Errorf("included = %v", got)
	}

	attachTestPolicy(t, db, "nodb", "Deny", AbilityRead, "database:secret", store.PrincipalTypeToken, "lim")
	scoped := authedRequest(t, cookie, http.MethodGet, path+"?include=databases", "")
	scoped.Header.Del("Cookie")
	scoped.Header.Set("Authorization", "Bearer "+limitedToken(t, db, []string{AbilityRead}, AbilityRead, "unrelated"))
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, scoped)
	var got []appResourceUsageResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("scoped = %d %s", rec.Code, rec.Body.String())
	}
	for _, u := range got {
		if u.Name == "secret" {
			t.Errorf("token denied database:secret sees it: %+v", got)
		}
	}
	if !slices.ContainsFunc(got, func(u appResourceUsageResource) bool { return u.Name == "main" }) {
		t.Errorf("token lost database main: %+v", got)
	}
}
