package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestSandboxLifecycle(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "my-saas", CreatedAt: "2026-09-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_src", ProjectID: "proj_1", Name: "staging", CreatedAt: "2026-09-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "levelrail/web:1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceProject(ctx, "web", "proj_1"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, "web", "env_src"); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.runtimeSettings.Set(ctx, runtimesettings.KeySandboxesMaxTTLSeconds, json.RawMessage("3600"), "test"); err != nil {
		t.Fatal(err)
	}
	abilities := []string{AbilityRead, AbilityWrite, AbilityDeploy}
	for _, id := range []string{"tok_owner", "tok_other"} {
		if err := db.SaveAPIToken(ctx, store.APIToken{ID: id, Name: id, TokenHash: hashToken("sbx-" + id), Abilities: abilities}); err != nil {
			t.Fatal(err)
		}
	}
	send := func(tok, method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, bearerRequest(method, path, body, "sbx-"+tok))
		return rec
	}

	rec := send("tok_owner", http.MethodPost, "/api/v1/sandboxes", `{"source_environment_id":"env_src","ref":"feature/x","name":"try-x","ttl_seconds":3000}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d: %s", rec.Code, rec.Body.String())
	}
	var sb sandboxResource
	if err := json.Unmarshal(rec.Body.Bytes(), &sb); err != nil {
		t.Fatal(err)
	}
	if sb.Ref != "feature/x" || len(sb.Apps) != 1 {
		t.Fatalf("sandbox = %+v", sb)
	}
	if _, err := db.GetDesiredService(ctx, sb.Apps[0]); err != nil {
		t.Fatalf("sandbox app missing: %v", err)
	}

	var owned, other []sandboxResource
	if r := send("tok_owner", http.MethodGet, "/api/v1/sandboxes", ""); r.Code != http.StatusOK || json.Unmarshal(r.Body.Bytes(), &owned) != nil || len(owned) != 1 {
		t.Fatalf("owner list = %d %s", r.Code, r.Body.String())
	}
	if r := send("tok_other", http.MethodGet, "/api/v1/sandboxes", ""); r.Code != http.StatusOK || json.Unmarshal(r.Body.Bytes(), &other) != nil || len(other) != 0 {
		t.Fatalf("other list = %d %s", r.Code, r.Body.String())
	}
	if r := send("tok_other", http.MethodGet, "/api/v1/sandboxes/"+sb.ID, ""); r.Code != http.StatusNotFound {
		t.Fatalf("other get = %d, want 404", r.Code)
	}

	if r := send("tok_owner", http.MethodPost, "/api/v1/sandboxes/"+sb.ID+"/extend", `{"ttl_seconds":1000}`); r.Code != http.StatusBadRequest {
		t.Fatalf("extend past max = %d, want 400: %s", r.Code, r.Body.String())
	}
	if r := send("tok_owner", http.MethodPost, "/api/v1/sandboxes/"+sb.ID+"/extend", `{"ttl_seconds":300}`); r.Code != http.StatusOK {
		t.Fatalf("extend within max = %d: %s", r.Code, r.Body.String())
	}

	n, err := rt.SweepSandboxes(ctx, time.Now().Add(2*time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("sweep = %d, %v; want 1", n, err)
	}
	if _, err := db.GetDesiredService(ctx, sb.Apps[0]); err == nil {
		t.Fatal("sandbox app survived the sweep")
	}
	if _, err := db.GetSandbox(ctx, sb.ID); err == nil {
		t.Fatal("sandbox row survived the sweep")
	}
	if n, err := rt.SweepSandboxes(ctx, time.Now().Add(2*time.Hour)); err != nil || n != 0 {
		t.Fatalf("second sweep = %d, %v; want 0", n, err)
	}
}

func TestSandboxBuildsCommitRef(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	secrets := newFakeGitSourceSecrets()
	rt.gitSourceSecrets = secrets
	rt.builder = &fakeBuilder{tag: "web:sbx"}
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "my-saas", CreatedAt: "2026-09-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "levelrail/web:1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceProject(ctx, "web", "proj_1"); err != nil {
		t.Fatal(err)
	}
	seedGitSourceForSchedule(t, db)
	if err := db.SetGitSourceAppAuth(ctx, "web", false); err != nil {
		t.Fatal(err)
	}
	if err := secrets.SetValue(ctx, store.GitSourceSecretsKey("web"), gitSourceTokenKey, "private-token"); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var fetched []string
	done := make(chan struct{}, 1)
	rt.gitSourceFetch = func(_ context.Context, _, sha, _ string) (string, func(), error) {
		mu.Lock()
		fetched = append(fetched, sha)
		mu.Unlock()
		select {
		case done <- struct{}{}:
		default:
		}
		return t.TempDir(), func() {}, nil
	}
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "tok_c", Name: "tok_c", TokenHash: hashToken("sbx-tok_c"), Abilities: []string{AbilityRead, AbilityWrite, AbilityDeploy}}); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodPost, "/api/v1/sandboxes", `{"source_app":"web","ref":"3F2A9C1","name":"try-sha"}`, "sbx-tok_c"))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d: %s", rec.Code, rec.Body.String())
	}
	var sb sandboxResource
	if err := json.Unmarshal(rec.Body.Bytes(), &sb); err != nil {
		t.Fatal(err)
	}
	if sb.Ref != "3f2a9c1" || sb.Status != sandboxStatusBuilding {
		t.Fatalf("sandbox = %+v, want lowercase commit ref and building", sb)
	}
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("no build was requested for the commit")
	}
	mu.Lock()
	if len(fetched) != 1 || fetched[0] != "3f2a9c1" {
		t.Fatalf("fetched = %v, want the commit 3f2a9c1", fetched)
	}
	mu.Unlock()
	if ok, err := secrets.Exists(ctx, store.GitSourceSecretsKey(sb.Apps[0]), gitSourceTokenKey); err != nil || !ok {
		t.Fatalf("sandbox app did not receive the git credential: %v %v", ok, err)
	}
	if gs, err := db.GetGitSource(ctx, sb.Apps[0]); err != nil || gs.AppAuth {
		t.Fatalf("sandbox git source = %+v, %v, want the source app's missing App right kept", gs, err)
	}
}

func TestSandboxTeardownKeepsProtected(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "p", CreatedAt: "2026-09-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_sb", ProjectID: "proj_1", Name: "sandbox-k", CreatedAt: "2026-09-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"sb-keep", "sb-go"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: n, Image: "levelrail/web:1", Port: 3000}); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"sb-keep", "sb-go"} {
		if err := db.SetServiceEnvironment(ctx, n, "env_sb"); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SetAppProtection(ctx, "sb-keep", "pinned", "test"); err != nil {
		t.Fatal(err)
	}
	sb := store.Sandbox{ID: "sbx_k", Name: "k", Kind: store.SandboxKind, EnvironmentID: "env_sb", Apps: []string{"sb-keep", "sb-go"}, Status: sandboxStatusReady, CreatedAt: 1, ExpiresAt: 2}
	if err := db.SaveSandbox(ctx, sb); err != nil {
		t.Fatal(err)
	}
	n, err := rt.SweepSandboxes(ctx, time.Now().Add(time.Hour))
	if err != nil || n != 0 {
		t.Fatalf("sweep = %d, %v; want 0 reaped", n, err)
	}
	if _, err := db.GetDesiredService(ctx, "sb-keep"); err != nil {
		t.Fatalf("protected app was removed: %v", err)
	}
	if _, err := db.GetDesiredService(ctx, "sb-go"); err == nil {
		t.Fatal("unprotected app should be removed")
	}
	if _, err := db.GetEnvironment(ctx, "env_sb"); err != nil {
		t.Fatalf("environment removed with a blocked app: %v", err)
	}
	if _, err := db.GetSandbox(ctx, "sbx_k"); err != nil {
		t.Fatalf("sandbox row dropped: %v", err)
	}
}

func TestSandboxCreateNameCollisionKeepsExistingApp(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "p", CreatedAt: "2026-09-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"api", "api-prod"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: n, Image: "levelrail/web:1", Port: 3000}); err != nil {
			t.Fatal(err)
		}
		if err := db.UpdateServiceProject(ctx, n, "proj_1"); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "tok_c", Name: "c", TokenHash: hashToken("sbx-c"), Abilities: []string{AbilityRead, AbilityWrite, AbilityDeploy}}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodPost, "/api/v1/sandboxes", `{"source_app":"api","ref":"main","name":"prod","ttl_seconds":300}`, "sbx-c"))
	if rec.Code == http.StatusCreated {
		t.Fatalf("create should fail on the taken name: %s", rec.Body.String())
	}
	if _, err := db.GetDesiredService(ctx, "api-prod"); err != nil {
		t.Fatalf("existing app was removed by rollback: %v", err)
	}
}

func TestSandboxTeardownKeepsMovedApp(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "p", CreatedAt: "2026-09-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	for _, e := range []string{"env_sb", "env_other"} {
		if err := db.SaveEnvironment(ctx, store.Environment{ID: e, ProjectID: "proj_1", Name: e, CreatedAt: "2026-09-01T00:00:00Z"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "moved", Image: "levelrail/web:1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, "moved", "env_other"); err != nil {
		t.Fatal(err)
	}
	sb := store.Sandbox{ID: "sbx_m", Name: "m", Kind: store.SandboxKind, EnvironmentID: "env_sb", Apps: []string{"moved"}, Status: sandboxStatusReady, CreatedAt: 1, ExpiresAt: 2}
	if err := db.SaveSandbox(ctx, sb); err != nil {
		t.Fatal(err)
	}
	if err := rt.teardownSandbox(ctx, sb); !errors.Is(err, errSandboxKept) {
		t.Fatalf("teardown = %v, want kept", err)
	}
	if _, err := db.GetDesiredService(ctx, "moved"); err != nil {
		t.Fatalf("moved app was removed: %v", err)
	}
}

// failingGitSources makes the overrides step fail after the clones are saved.
type failingGitSources struct{ GitSourceStore }

func (failingGitSources) GetGitSource(context.Context, string) (*store.GitSource, error) {
	return nil, errors.New("git source store down")
}

func TestSandboxCreateFailureAfterCloneReleasesNames(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "p", CreatedAt: "2026-09-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "api", Image: "levelrail/web:1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceProject(ctx, "api", "proj_1"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "tok_f", Name: "f", TokenHash: hashToken("sbx-f"), Abilities: []string{AbilityRead, AbilityWrite, AbilityDeploy}}); err != nil {
		t.Fatal(err)
	}
	rt.gitSources = failingGitSources{db}
	done := make(chan int, 1)
	go func() {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodPost, "/api/v1/sandboxes", `{"source_app":"api","ref":"main","name":"lockfree","ttl_seconds":300}`, "sbx-f"))
		done <- rec.Code
	}()
	select {
	case code := <-done:
		if code != http.StatusInternalServerError {
			t.Fatalf("create status = %d, want 500", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("sandbox create hung after a failure past the name locks")
	}
	locked := make(chan struct{})
	go func() {
		lockAppName("api-lockfree")()
		close(locked)
	}()
	select {
	case <-locked:
	case <-time.After(5 * time.Second):
		t.Fatal("app name lock still held after a failed create")
	}
	if _, err := db.GetDesiredService(ctx, "api-lockfree"); !errors.Is(err, store.ErrServiceNotFound) {
		t.Fatalf("half built clone left behind: %v", err)
	}
}
