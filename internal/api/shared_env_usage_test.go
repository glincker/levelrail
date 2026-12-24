package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestSharedEnvRemovalRefusedWhileAppsInherit(t *testing.T) {
	rt, db := newTestRouterWithSecrets(t, &fakeSecretSetter{})
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "shop", CreatedAt: "2026-08-16T00:00:00Z"}); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	for _, svc := range []store.DesiredService{
		{Name: "web", Image: "web:1", Port: 3000},
		{Name: "worker", Image: "worker:1", Port: 3000, Env: map[string]string{"LOG_LEVEL": "debug"}},
	} {
		if err := db.SaveDesiredService(ctx, svc); err != nil {
			t.Fatalf("seed service: %v", err)
		}
		if err := db.UpdateServiceProject(ctx, svc.Name, "proj_1"); err != nil {
			t.Fatalf("file service: %v", err)
		}
	}
	do := func(method, url, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, url, body))
		return rec
	}
	if rec := do(http.MethodPut, "/api/v1/projects/proj_1/env", `{"LOG_LEVEL":"info","REGION":"eu"}`); rec.Code != http.StatusOK {
		t.Fatalf("seed vars: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodPut, "/api/v1/projects/proj_1/env/secrets/API_KEY", `{"value":"v"}`); rec.Code != http.StatusNoContent {
		t.Fatalf("seed secret: %d %s", rec.Code, rec.Body.String())
	}

	rec := do(http.MethodGet, "/api/v1/projects/proj_1/env/usage?key=LOG_LEVEL", "")
	var usage []sharedKeyUsage
	if err := json.Unmarshal(rec.Body.Bytes(), &usage); err != nil {
		t.Fatalf("usage: %d %s", rec.Code, rec.Body.String())
	}
	if len(usage) != 1 || !slices.Equal(usage[0].Apps, []string{"web"}) {
		t.Fatalf("usage = %+v, want only web (worker overrides)", usage)
	}

	for _, tc := range []struct{ method, url, body string }{
		{http.MethodDelete, "/api/v1/projects/proj_1/env/secrets/API_KEY", ""},
		{http.MethodPut, "/api/v1/projects/proj_1/env", `{"REGION":"eu"}`},
	} {
		rec := do(tc.method, tc.url, tc.body)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), sharedEnvInUseCode) || !strings.Contains(rec.Body.String(), "web") {
			t.Fatalf("%s %s: %d %s, want in-use refusal", tc.method, tc.url, rec.Code, rec.Body.String())
		}
		if rec := do(tc.method, tc.url+"?force=true", tc.body); rec.Code >= 300 {
			t.Fatalf("forced %s %s: %d %s", tc.method, tc.url, rec.Code, rec.Body.String())
		}
	}
	if rec := do(http.MethodDelete, "/api/v1/projects/proj_1/env/secrets/API_KEY", ""); rec.Code != http.StatusNoContent {
		t.Errorf("repeat delete = %d, want idempotent 204", rec.Code)
	}
}

func TestSharedEnvInUseMessageCountsHiddenApps(t *testing.T) {
	got := sharedEnvInUseMessage([]sharedKeyUsage{{Key: "A", Apps: []string{"web"}, HiddenApps: 2}, {Key: "B", HiddenApps: 1}})
	want := "shared variable A is used by web and 2 you cannot read; B is used by 1 you cannot read; pass force=true to remove anyway"
	if got != want {
		t.Errorf("message = %q", got)
	}
}

func TestSharedEnvChangeMarksInheritingApps(t *testing.T) {
	rt, db, cookie := newTimelineRouter(t)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "shop", CreatedAt: "2026-08-16T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "worker", Image: "worker:1", Port: 3000, Env: map[string]string{"REGION": "own", "API_KEY": "own"}}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"web", "worker"} {
		if err := db.UpdateServiceProject(ctx, name, "proj_1"); err != nil {
			t.Fatal(err)
		}
	}
	const env, secret = "/api/v1/projects/proj_1/env", "/api/v1/projects/proj_1/env/secrets/API_KEY"
	for _, step := range []struct {
		name, method, url, body string
		web                     bool
	}{
		{"add variable", http.MethodPut, env, `{"REGION":"eu"}`, true},
		{"same variables", http.MethodPut, env, `{"REGION":"eu"}`, false},
		{"change variable", http.MethodPut, env, `{"REGION":"us"}`, true},
		{"set secret", http.MethodPut, secret, `{"value":"one"}`, true},
		{"same secret", http.MethodPut, secret, `{"value":"one"}`, false},
		{"change secret", http.MethodPut, secret, `{"value":"two"}`, true},
		{"delete secret", http.MethodDelete, secret + "?force=true", "", true},
		{"remove variable", http.MethodPut, env + "?force=true", `{}`, true},
	} {
		for _, name := range []string{"web", "worker"} {
			if err := db.RestartService(ctx, name); err != nil {
				t.Fatal(err)
			}
		}
		snapshotFor(t, db, nil)
		before, _ := db.GetDesiredService(ctx, "web")
		if rec := serve(rt, authedRequest(t, cookie, step.method, step.url, step.body)); rec.Code >= 300 {
			t.Fatalf("%s = %d %s", step.name, rec.Code, rec.Body.String())
		}
		if got := pending(t, rt, cookie).Pending; got != step.web {
			t.Errorf("%s: web pending = %v, want %v", step.name, got, step.web)
		}
		if after, _ := db.GetDesiredService(ctx, "web"); after.RestartNonce != before.RestartNonce {
			t.Errorf("%s restarted the app", step.name)
		}
		if worker, _ := db.GetDesiredService(ctx, "worker"); worker.EnvDirty {
			t.Errorf("%s marked worker, which overrides the key", step.name)
		}
	}
}
