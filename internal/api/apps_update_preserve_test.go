package api

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/dockerguard"
	"github.com/glincker/levelrail/internal/store"
)

func seedFullApp(t *testing.T, db *store.DB) store.DesiredService {
	t.Helper()
	hostPort := 18080
	svc := store.DesiredService{
		Name: "full", Image: "x:1", Port: 8080, HostPort: &hostPort,
		Domains:          []string{"full.example.test"},
		Env:              map[string]string{"MODE": "prod", "DB_PASSWORD": "hunter2"},
		Command:          []string{"server", "--listen", ":8080"},
		Entrypoint:       []string{"/bin/sh", "-c"},
		User:             "1000:1000",
		WorkingDir:       "/srv/app",
		Labels:           map[string]string{"team": "core"},
		Resources:        &store.ServiceResources{MemoryBytes: 256 << 20, NanoCPUs: 500_000_000},
		Health:           &store.ServiceHealth{Readiness: &store.ServiceProbe{Path: "/ready"}},
		Hooks:            &store.ServiceHooks{PreDeploy: "migrate"},
		Strategy:         "recreate",
		Replicas:         2,
		DependsOn:        []string{"db"},
		DependsOnHealthy: []string{"db"},
	}
	if err := db.SaveDesiredService(t.Context(), svc); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetDesiredService(t.Context(), "full")
	if err != nil {
		t.Fatal(err)
	}
	return *got
}

func putFullApp(t *testing.T, rt *Router, cookie *http.Cookie, body string) {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/full", body))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT %s: status = %d body = %s", body, rec.Code, rec.Body.String())
	}
}

func TestAppsPutEnvOnlyKeepsEveryOtherField(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	before := seedFullApp(t, db)

	putFullApp(t, rt, cookie, `{"env":{"MODE":"dev"}}`)
	got, err := db.GetDesiredService(t.Context(), "full")
	if err != nil {
		t.Fatal(err)
	}
	if got.Env["MODE"] != "dev" || len(got.Env) != 1 {
		t.Fatalf("env = %v, want only MODE=dev", got.Env)
	}
	want := before
	want.Env, want.EnvDirty, want.Rev = got.Env, got.EnvDirty, got.Rev
	if !reflect.DeepEqual(*got, want) {
		t.Fatalf("env-only PUT changed other fields:\n got %+v\nwant %+v", *got, want)
	}
}

func TestAppsPutExplicitEmptyClears(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedFullApp(t, db)

	putFullApp(t, rt, cookie, `{"command":[],"labels":{},"domains":[],"env":{},"resources":null,"health":null,"hooks":null,"host_port":null}`)
	got, err := db.GetDesiredService(t.Context(), "full")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Command) != 0 || len(got.Labels) != 0 || len(got.Domains) != 0 || len(got.Env) != 0 ||
		got.Resources != nil || got.Health != nil || got.Hooks != nil || got.HostPort != nil {
		t.Fatalf("explicit empties did not clear: %+v", *got)
	}
	if !slices.Equal(got.Entrypoint, []string{"/bin/sh", "-c"}) || !slices.Equal(got.DependsOnHealthy, []string{"db"}) {
		t.Fatalf("PUT dropped fields it cannot express: %+v", *got)
	}
}

func TestAppsPutRoundTripIsNoOp(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	before := seedFullApp(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/full", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d body = %s", rec.Code, rec.Body.String())
	}
	putFullApp(t, rt, cookie, rec.Body.String())
	got, err := db.GetDesiredService(t.Context(), "full")
	if err != nil {
		t.Fatal(err)
	}
	// Every save bumps the row revision; it is not a field the PUT may change.
	before.Rev = got.Rev
	if !reflect.DeepEqual(*got, before) {
		t.Fatalf("GET then PUT changed desired state:\n got %+v\nwant %+v", *got, before)
	}
	// Same applied fields and env means the reconciler sees no drift and recreates nothing.
	if !maps.Equal(store.AppliedFields(*got), store.AppliedFields(before)) || got.EnvDirty {
		t.Fatalf("round trip produced drift: fields %v vs %v, env_dirty %v", store.AppliedFields(*got), store.AppliedFields(before), got.EnvDirty)
	}
}

func TestAppsPutUnicodeFoldedKeysCountAsSent(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedFullApp(t, db)

	// A long s (U+017F) and a Kelvin sign (U+212A) fold to "s" and "k", so json decodes them into
	// labels and hooks; they must count as sent and not be refilled from storage.
	putFullApp(t, rt, cookie, `{"label\u017f":{"team":"new"},"hoo\u212as":{"pre_deploy":"other"}}`)
	got, err := db.GetDesiredService(t.Context(), "full")
	if err != nil {
		t.Fatal(err)
	}
	if got.Labels["team"] != "new" {
		t.Fatalf("labels = %v, want team=new", got.Labels)
	}
	if got.Hooks == nil || got.Hooks.PreDeploy != "other" {
		t.Fatalf("hooks = %+v, want pre_deploy other", got.Hooks)
	}
}

func TestAppsPutNextCache(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		body   string
		status int
		want   string
	}{
		{"invalid rejected", `{"next_cache":"memcached"}`, http.StatusBadRequest, "redis"},
		{"redis accepted without a linked database", `{"next_cache":"redis"}`, http.StatusOK, "redis"},
		{"none overrides", `{"next_cache":"none"}`, http.StatusOK, "none"},
		{"omitted keeps stored value", `{"env":{"MODE":"dev"}}`, http.StatusOK, "none"},
	}
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedFullApp(t, db)
	// Subtests share one stored app and run in order: each starts from the previous result.
	for _, tc := range cases {
		if tc.name == "invalid rejected" {
			putFullApp(t, rt, cookie, `{"next_cache":"redis"}`)
		}
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/full", tc.body))
		if rec.Code != tc.status {
			t.Fatalf("%s: status = %d body = %s", tc.name, rec.Code, rec.Body.String())
		}
		got, err := db.GetDesiredService(t.Context(), "full")
		if err != nil {
			t.Fatal(err)
		}
		if got.NextCache != tc.want {
			t.Fatalf("%s: stored next_cache = %q, want %q", tc.name, got.NextCache, tc.want)
		}
	}
}

func TestPreserveUnsentAppFields_PortChangeDropsHostGrants(t *testing.T) {
	granted := []string{"CHOWN", dockerguard.HostNetworkGrantCap, dockerguard.DeviceGrantCap("/dev/kvm")}
	other := 9090
	cases := []struct {
		name string
		mut  func(*store.DesiredService)
		want []string
	}{
		{"unchanged", func(*store.DesiredService) {}, granted},
		{"port changed", func(d *store.DesiredService) { d.Port = other }, []string{"CHOWN"}},
		{"published ports changed", func(d *store.DesiredService) {
			d.PublishedPorts = []store.PublishedPort{{ContainerPort: 53, Protocol: "udp"}}
		}, []string{"CHOWN"}},
	}
	for _, c := range cases {
		existing := store.DesiredService{Name: "a", Image: "x:1", Port: 8080, GrantedCaps: granted}
		desired := store.DesiredService{Name: "a", Image: "x:1", Port: 8080}
		c.mut(&desired)
		preserveUnsentAppFields(&desired, existing, appResource{Name: "a"}, false)
		if !slices.Equal(desired.GrantedCaps, c.want) {
			t.Errorf("%s: caps = %v, want %v", c.name, desired.GrantedCaps, c.want)
		}
	}
}

func TestAppsPutUserAndWorkingDirSetAndClear(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedFullApp(t, db)
	for _, c := range []struct{ body, user, dir string }{
		{`{"user":"app","working_dir":"/data"}`, "app", "/data"},
		{`{"user":"","working_dir":""}`, "", ""},
	} {
		putFullApp(t, rt, cookie, c.body)
		got, err := db.GetDesiredService(t.Context(), "full")
		if err != nil {
			t.Fatal(err)
		}
		if got.User != c.user || got.WorkingDir != c.dir {
			t.Fatalf("PUT %s stored user=%q working_dir=%q", c.body, got.User, got.WorkingDir)
		}
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/full", `{"working_dir":"relative"}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("relative working_dir = %d %s", rec.Code, rec.Body.String())
	}
}

// A compose empty entrypoint is stored as [""] and a later PUT copies it back.
func TestAppsPutKeepsStoredEmptyEntrypoint(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	svc := seedFullApp(t, db)
	svc.Entrypoint = []string{""}
	if err := db.SaveDesiredService(t.Context(), svc); err != nil {
		t.Fatal(err)
	}

	putFullApp(t, rt, cookie, `{"env":{"MODE":"dev"}}`)
	got, err := db.GetDesiredService(t.Context(), "full")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Entrypoint, []string{""}) || got.Env["MODE"] != "dev" {
		t.Fatalf("entrypoint = %q env = %v", got.Entrypoint, got.Env)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/full", `{"entrypoint":["","x"]}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty program with arguments: status = %d body = %s", rec.Code, rec.Body.String())
	}
}
