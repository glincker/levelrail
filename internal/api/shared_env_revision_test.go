package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// assertSharedEnvRevision drives the If-Match contract on one shared env route that starts empty.
func assertSharedEnvRevision(t *testing.T, rt *Router, cookie *http.Cookie, path string, stored func() (map[string]string, error)) {
	t.Helper()
	do := func(method, body, match string) *httptest.ResponseRecorder {
		req := authedRequest(t, cookie, method, path, body)
		if match != "" {
			req.Header.Set("If-Match", match)
		}
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec
	}

	first := do(http.MethodGet, "", "").Header().Get("ETag")
	if first == "" {
		t.Fatal("GET has no ETag")
	}
	saved := do(http.MethodPut, `{"LOG_LEVEL":"verbose-value"}`, first)
	if saved.Code != http.StatusOK {
		t.Fatalf("current If-Match status = %d, body = %s", saved.Code, saved.Body.String())
	}
	second := saved.Header().Get("ETag")
	if second == first || strings.Contains(second, "verbose-value") {
		t.Errorf("ETag after write = %q, before = %q", second, first)
	}
	if got := do(http.MethodGet, "", "").Header().Get("ETag"); got != second {
		t.Errorf("GET ETag = %q, want %q", got, second)
	}

	stale := do(http.MethodPut, `{"LOG_LEVEL":"lost"}`, first)
	if stale.Code != http.StatusConflict || !strings.Contains(stale.Body.String(), "env_changed") {
		t.Fatalf("stale If-Match status = %d, body = %s", stale.Code, stale.Body.String())
	}
	vars, err := stored()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if vars["LOG_LEVEL"] != "verbose-value" {
		t.Errorf("stored after refusal = %+v", vars)
	}

	if rec := do(http.MethodPut, `{"LOG_LEVEL":"debug"}`, ""); rec.Code != http.StatusOK {
		t.Errorf("no If-Match status = %d, body = %s", rec.Code, rec.Body.String())
	} else if rec.Header().Get("ETag") == second {
		t.Error("ETag did not change with the value")
	}

	// Writing a guess over an equal value must not bring the old revision back.
	before := do(http.MethodGet, "", "").Header().Get("ETag")
	time.Sleep(5 * time.Millisecond) // rows carry millisecond write times
	again := do(http.MethodPut, `{"LOG_LEVEL":"debug"}`, "")
	if again.Code != http.StatusOK || again.Header().Get("ETag") == before {
		t.Errorf("same value written again: status = %d, ETag = %q, want it to differ from before", again.Code, again.Header().Get("ETag"))
	}
	if rec := do(http.MethodPut, `{"LOG_LEVEL":"debug"}`, before); rec.Code != http.StatusConflict {
		t.Errorf("If-Match from before an equal write = %d, want 409", rec.Code)
	}
}

// holdSharedEnvWrites runs send while another shared env write is in progress. It fails when send
// does not wait, and calls during before letting it go on.
func holdSharedEnvWrites(t *testing.T, send, during func()) {
	t.Helper()
	sharedEnvWriteMu.Lock()
	unlock := sync.OnceFunc(sharedEnvWriteMu.Unlock)
	defer unlock()
	done := make(chan struct{})
	go func() {
		defer close(done)
		send()
	}()
	select {
	case <-done:
		t.Fatal("the write did not wait for the one in progress")
	case <-time.After(150 * time.Millisecond):
	}
	during()
	unlock()
	<-done
}

func TestSharedEnvRevision_SecretKeyMakesPlainEditStale(t *testing.T) {
	rt, db, _, cookie, _ := newSharedRotationRig(t, "")
	seedScopeProject(t, db)
	const path = "/api/v1/projects/proj_s/env"
	get := serve(rt, authedRequest(t, cookie, http.MethodGet, path, ""))
	if rec := serve(rt, authedRequest(t, cookie, http.MethodPut, path+"/secrets/API_KEY", `{"value":"v1"}`)); rec.Code != http.StatusNoContent {
		t.Fatalf("set secret = %d: %s", rec.Code, rec.Body.String())
	}

	req := authedRequest(t, cookie, http.MethodPut, path, `{"API_KEY":"plain"}`)
	req.Header.Set("If-Match", get.Header().Get("ETag"))
	if rec := serve(rt, req); rec.Code != http.StatusConflict {
		t.Fatalf("plain save from before the secret = %d, want 409: %s", rec.Code, rec.Body.String())
	}
	keys, err := db.ListProjectSecretEnvKeys(context.Background(), "proj_s")
	if err != nil || !slices.Contains(keys, "API_KEY") {
		t.Fatalf("secret keys = %v, err = %v, want API_KEY still secret", keys, err)
	}
}

func TestSharedEnvSecretWrites_WaitForAWriteInProgress(t *testing.T) {
	rt, db, mgr, cookie, _ := newSharedRotationRig(t, "")
	seedScopeProject(t, db)
	ctx := context.Background()
	const path = "/api/v1/projects/proj_s/env/secrets/API_KEY"
	// want "" means the key is not marked secret.
	expect := func(want string) {
		t.Helper()
		keys, err := db.ListProjectSecretEnvKeys(ctx, "proj_s")
		if err != nil {
			t.Fatalf("list secret keys: %v", err)
		}
		if marked := slices.Contains(keys, "API_KEY"); marked != (want != "") {
			t.Fatalf("API_KEY marked = %v, want %v", marked, want != "")
		}
		if want == "" {
			return
		}
		if got, err := mgr.Resolve(ctx, store.ProjectEnvSecretsKey("proj_s"), "API_KEY"); err != nil || got != want {
			t.Fatalf("API_KEY = %q, err = %v, want %q", got, err, want)
		}
	}

	var rec *httptest.ResponseRecorder
	set := authedRequest(t, cookie, http.MethodPut, path, `{"value":"v1"}`)
	holdSharedEnvWrites(t, func() { rec = serve(rt, set) }, func() { expect("") })
	if rec.Code != http.StatusNoContent {
		t.Fatalf("set = %d: %s", rec.Code, rec.Body.String())
	}
	expect("v1")

	var rotateErr error
	holdSharedEnvWrites(t, func() {
		rotateErr = rotationBackend{rt: rt}.sharedSetValue(ctx, sharedPolicyName(sharedKindProject, "proj_s"), "API_KEY", "v2")
	}, func() { expect("v1") })
	if rotateErr != nil {
		t.Fatalf("rotate: %v", rotateErr)
	}
	expect("v2")

	del := authedRequest(t, cookie, http.MethodDelete, path, "")
	holdSharedEnvWrites(t, func() { rec = serve(rt, del) }, func() { expect("v2") })
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d: %s", rec.Code, rec.Body.String())
	}
	expect("")
}

func TestSharedEnvRevision_Project(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "web", CreatedAt: "2026-08-25T00:00:00Z"}); err != nil {
		t.Fatalf("SaveProject() error = %v", err)
	}
	assertSharedEnvRevision(t, rt, cookie, "/api/v1/projects/proj_1/env", func() (map[string]string, error) {
		return db.ListProjectEnvVars(ctx, "proj_1")
	})
}

func TestSharedEnvRevision_Organization(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveOrganization(ctx, store.Organization{ID: "org_1", Name: "acme", CreatedAt: "2026-08-24T00:00:00Z"}); err != nil {
		t.Fatalf("SaveOrganization() error = %v", err)
	}
	assertSharedEnvRevision(t, rt, cookie, "/api/v1/organizations/org_1/env", func() (map[string]string, error) {
		return db.ListOrganizationEnvVars(ctx, "org_1")
	})
}

// lockProbeWriter records whether another shared env write could start while the body is sent.
type lockProbeWriter struct {
	*httptest.ResponseRecorder
	free bool
}

func (w *lockProbeWriter) Write(b []byte) (int, error) {
	if w.free = sharedEnvWriteMu.TryLock(); w.free {
		sharedEnvWriteMu.Unlock()
	}
	return w.ResponseRecorder.Write(b)
}

func TestSetSharedEnv_ReleasesWriteLockBeforeResponding(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedScopeProject(t, db)
	if err := db.SaveOrganization(t.Context(), store.Organization{ID: "org_1", Name: "acme", CreatedAt: "2026-08-24T00:00:00Z"}); err != nil {
		t.Fatalf("SaveOrganization() error = %v", err)
	}
	for id, scope := range map[string]sharedEnvScope{
		"org_1":       rt.organizationEnvScope(),
		"proj_s":      rt.projectEnvScope(),
		"env_relaxed": rt.environmentEnvScope(),
	} {
		t.Run(scope.label, func(t *testing.T) {
			req := authedRequest(t, cookie, http.MethodPut, "/", `{"LOG_LEVEL":"debug"}`)
			req.SetPathValue("id", id)
			w := &lockProbeWriter{ResponseRecorder: httptest.NewRecorder()}
			rt.handleSetSharedEnv(w, req, scope)
			if w.Code != http.StatusOK || w.Header().Get("ETag") == "" {
				t.Fatalf("status = %d, ETag = %q, body = %s", w.Code, w.Header().Get("ETag"), w.Body.String())
			}
			if !w.free {
				t.Error("the write lock is still held while the response is sent")
			}
		})
	}
}
