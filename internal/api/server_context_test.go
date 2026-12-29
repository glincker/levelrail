package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/store"
)

func seedServerContext(t *testing.T, db *store.DB) {
	t.Helper()
	ctx := context.Background()
	for _, svc := range []store.DesiredService{
		{Name: "shop", Image: "img:v1", Port: 8080, Domains: []string{"shop.example.com"}, Env: map[string]string{"API_KEY": "s3cr3t-value-123"}},
		{Name: "hidden", Image: "img:v1", Port: 8080, Domains: []string{"hidden.example.com"}},
	} {
		if err := db.SaveDesiredService(ctx, svc); err != nil {
			t.Fatalf("seed app: %v", err)
		}
	}
	for _, name := range []string{"main", "hidden-db"} {
		if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: name, Engine: store.EngineRedis, Version: "7"}); err != nil {
			t.Fatalf("seed database: %v", err)
		}
	}
	if err := db.SaveNode(ctx, store.Node{ID: "n1", Name: "worker-one", Address: "10.9.8.7"}); err != nil {
		t.Fatalf("seed node: %v", err)
	}
}

func getServerContext(t *testing.T, rt *Router, token string) (apiclient.ServerContext, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/server-context", nil)
	bearer(token)(req)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET server-context = %d %s", rec.Code, rec.Body.String())
	}
	var out apiclient.ServerContext
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return out, rec.Body.String()
}

func TestServerContextIsFilteredToTheCaller(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	seedServerContext(t, db)
	root := seedMatrixToken(t, db, "root", []string{AbilityRoot})
	reader := seedMatrixToken(t, db, "reader", []string{AbilityRead})
	attachTestPolicy(t, db, "deny-app", "Deny", "*", "app:hidden", store.PrincipalTypeToken, "reader")
	attachTestPolicy(t, db, "deny-db", "Deny", "*", "database:hidden-db", store.PrincipalTypeToken, "reader")

	all, body := getServerContext(t, rt, root)
	if len(all.Apps) != 2 || len(all.Databases) != 2 || len(all.Domains) != 2 || len(all.Servers) != 1 {
		t.Fatalf("root context = %s", body)
	}
	for _, leak := range []string{"s3cr3t-value-123", "10.9.8.7", "matrix-secret"} {
		if strings.Contains(body, leak) {
			t.Fatalf("context leaks %q: %s", leak, body)
		}
	}

	got, body := getServerContext(t, rt, reader)
	for _, leak := range []string{"hidden", "worker-one", "s3cr3t-value-123"} {
		if strings.Contains(body, leak) {
			t.Fatalf("reader context shows %q: %s", leak, body)
		}
	}
	if len(got.Apps) != 1 || len(got.Databases) != 1 || len(got.Domains) != 1 || len(got.Servers) != 0 || !got.Caller.LimitedByPolicies {
		t.Fatalf("reader context = %s", body)
	}
}

func TestServerContextRequiresSignIn(t *testing.T) {
	t.Parallel()
	rt, _ := newTestRouter(t)
	assertRoutesRequireAuth(t, rt, []routeCase{{http.MethodGet, "/api/v1/server-context"}})
}

func TestFitServerContext(t *testing.T) {
	t.Parallel()
	out := apiclient.ServerContext{}
	for range 200 {
		out.Apps = append(out.Apps, apiclient.ServerContextApp{Name: strings.Repeat("a", 40)})
	}
	if err := fitServerContext(&out, 2048); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) > 2048 || len(out.Apps) == 0 || len(out.Apps)+out.Omitted["apps"] != 200 {
		t.Fatalf("size %d, kept %d, omitted %v", len(raw), len(out.Apps), out.Omitted)
	}
}

func TestServerContextFreezeInScope(t *testing.T) {
	t.Parallel()
	mine := func(app string) bool { return app == "a-web" }
	for name, tc := range map[string]struct {
		freeze store.DeployFreeze
		want   bool
	}{
		"instance wide":     {store.DeployFreeze{}, true},
		"own apps":          {store.DeployFreeze{Apps: []string{"a-web"}}, true},
		"mixed apps":        {store.DeployFreeze{Apps: []string{"a-web", "b-web"}}, false},
		"other environment": {store.DeployFreeze{Environment: "env_b"}, false},
	} {
		if got := serverContextFreezeInScope(tc.freeze, mine); got != tc.want {
			t.Errorf("%s: got %v, want %v", name, got, tc.want)
		}
	}
}

func TestServerContextListsMaintenanceFreezes(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	rt.SetScheduledMaintenance(db)
	seedServerContext(t, db)
	root := seedMatrixToken(t, db, "root", []string{AbilityRoot})
	reader := seedMatrixToken(t, db, "reader", []string{AbilityRead})
	attachTestPolicy(t, db, "deny-app", "Deny", "*", "app:hidden", store.PrincipalTypeToken, "reader")
	now := time.Now().UTC()
	for title, w := range map[string]store.MaintenanceWindow{
		"mine":      {Scope: store.MaintenanceScopeApp, Target: "shop", Freeze: true},
		"secret":    {Scope: store.MaintenanceScopeApp, Target: "hidden", Freeze: true},
		"no-freeze": {Scope: store.MaintenanceScopeApp, Target: "shop"},
	} {
		w.Title, w.StartsAt, w.EndsAt = title, now.Add(-time.Minute), now.Add(time.Hour)
		if _, err := db.InsertMaintenanceWindow(context.Background(), w); err != nil {
			t.Fatal(err)
		}
	}
	for token, want := range map[string][]string{root: {"mine", "secret"}, reader: {"mine"}} {
		out, _ := getServerContext(t, rt, token)
		var got []string
		for _, f := range out.Freezes {
			if !f.Active || f.Until == "" {
				t.Errorf("freeze %+v, want active with an end", f)
			}
			got = append(got, strings.TrimPrefix(f.Name, "maintenance: "))
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("freezes = %v, want %v", got, want)
		}
	}
}
