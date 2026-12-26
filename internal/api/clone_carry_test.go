package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func seedWiredApp(t *testing.T, db *store.DB) {
	t.Helper()
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{
		Name: "web", Image: "nginx:1@" + oldDigest, Port: 80,
		DatabaseEnv:    map[string]store.DatabaseEnvRef{"PGURL": {Database: "main", Field: "url"}},
		Files:          []store.ServiceFile{{Path: "/etc/app.conf", Content: "k=v"}},
		InitContainers: []spec.InitContainer{{Name: "init", Command: []string{"true"}}},
		Sidecars:       []spec.Sidecar{{Name: "side", Image: "busybox:1"}},
		DependsOn:      []string{"cache"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceDatabaseAttachment(ctx, "web", &store.DatabaseAttachment{DatabaseName: "main", EnvVar: "DATABASE_URL", Field: "url"}); err != nil {
		t.Fatal(err)
	}
}

func assertWiring(t *testing.T, db *store.DB, name string, files, databases bool) *store.DesiredService {
	t.Helper()
	got, err := db.GetDesiredService(context.Background(), name)
	if err != nil {
		t.Fatal(err)
	}
	if (len(got.Files) == 1) != files {
		t.Errorf("%s files = %+v, want kept=%v", name, got.Files, files)
	}
	if (got.DatabaseAttachment != nil) != databases || (len(got.DatabaseEnv) == 1) != databases {
		t.Errorf("%s database refs = %+v %+v, want kept=%v", name, got.DatabaseAttachment, got.DatabaseEnv, databases)
	}
	if len(got.InitContainers) != 1 || len(got.Sidecars) != 1 {
		t.Errorf("%s init/sidecars = %+v %+v", name, got.InitContainers, got.Sidecars)
	}
	return got
}

func TestCanaryCloneKeepsWiring(t *testing.T) {
	rt, db, _ := newSafetyRouter(t, stubResolver{digest: newDigest})
	seedWiredApp(t, db)
	if rec := canaryCall(t, rt.handleStartCanary, http.MethodPost, `{"image":"nginx:2"}`); rec.Code != http.StatusCreated {
		t.Fatalf("start = %d %s", rec.Code, rec.Body)
	}
	got := assertWiring(t, db, "web--canary", true, true)
	if !slices.Equal(got.DependsOn, []string{"cache"}) {
		t.Errorf("canary depends_on = %v", got.DependsOn)
	}
}

func TestCloneAppWiringFollowsCallerAccess(t *testing.T) {
	rt, db, manager := newCloneSecretsRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedWiredApp(t, db)
	ctx := context.Background()
	if err := db.UpdateServiceFiles(ctx, "web", []store.ServiceFile{{Path: "/etc/key", Secret: true}}); err != nil {
		t.Fatal(err)
	}
	if err := manager.SetValue(ctx, "web", store.FileSecretKey("/etc/key"), "pem"); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/clone", `{"new_name":"web-full","copy_secrets":true}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("clone = %d %s", rec.Code, rec.Body)
	}
	assertWiring(t, db, "web-full", true, true)
	if v, err := manager.Resolve(ctx, "web-full", store.FileSecretKey("/etc/key")); err != nil || v != "pem" {
		t.Errorf("secret file = %q, %v", v, err)
	}

	const plain = "clone-writer-token"
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "tok-w", Name: "tok-w", TokenHash: hashToken(plain), Abilities: []string{AbilityRead, AbilityWrite}}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/web/clone", strings.NewReader(`{"new_name":"web-limited"}`))
	req.Header.Set("Authorization", "Bearer "+plain)
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("limited clone = %d %s", rec.Code, rec.Body)
	}
	assertWiring(t, db, "web-limited", false, false)
}
