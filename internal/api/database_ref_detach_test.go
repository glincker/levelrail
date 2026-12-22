package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type stuckDetachStore struct{ AppStore }

func (s stuckDetachStore) SetServiceDatabaseEnvVar(ctx context.Context, name, envVar string, ref *store.DatabaseEnvRef) error {
	if ref == nil {
		return errors.New("write refused")
	}
	return s.AppStore.SetServiceDatabaseEnvVar(ctx, name, envVar, ref)
}

// A ref that cannot be removed is reported, marked dangling and audited.
func TestForceDeleteDatabaseReportsFailedDetach(t *testing.T) {
	fake := &fakeExecAppRuntime{inspectByNameCalls: make(chan struct{}, 4)}
	rt, db := newTestRouterWithExecRuntime(t, fake)
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)
	mustCreateDatabase(t, rt, cookie, `{"name":"main","engine":"redis","version":"7"}`)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/connections", `{"database":"main"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("connect status = %d, body = %s", rec.Code, rec.Body.String())
	}
	rt.apps = stuckDetachStore{rt.apps}

	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/databases/main?force=true", ""))
	if rec.Header().Get(detachFailedHeader) != "1" || rec.Header().Get(detachedAppsHeader) != "" {
		t.Fatalf("status = %d, failed = %q, detached = %q", rec.Code, rec.Header().Get(detachFailedHeader), rec.Header().Get(detachedAppsHeader))
	}
	svc, err := db.GetDesiredService(context.Background(), "web")
	if err != nil {
		t.Fatalf("get service: %v", err)
	}
	for k, ref := range svc.DatabaseEnv {
		if ref.Instance != store.DanglingDatabaseInstance {
			t.Fatalf("%s instance = %q, want dangling", k, ref.Instance)
		}
	}
	entries, err := db.ListAuditEntries(context.Background(), 10, nil, store.AuditEntryFilter{Action: AuditActionDatabaseRefsDetached})
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	if len(entries) != 1 || !strings.Contains(entries[0].Detail, `"env_var"`) || !strings.Contains(entries[0].Detail, refDangling) {
		t.Fatalf("audit entries = %+v", entries)
	}
}

// External delete waits on the database name lock, like the managed delete.
func TestExternalDatabaseDeleteTakesNameLock(t *testing.T) {
	rt, db, _, _, _ := newExternalTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	rec := viewerDo(t, rt, cookie, http.MethodPost, "/api/v1/external-databases", `{"name":"legacy","engine":"postgres","host":"coolify-pg","network":"coolify","username":"app","database":"appdb"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	unlock := lockAppName("legacy")
	done := make(chan int, 1)
	go func() {
		done <- viewerDo(t, rt, cookie, http.MethodDelete, "/api/v1/external-databases/legacy", "").Code
	}()
	select {
	case code := <-done:
		unlock()
		t.Fatalf("delete returned %d while the name was locked", code)
	case <-time.After(200 * time.Millisecond):
	}
	unlock()
	if code := <-done; code != http.StatusNoContent {
		t.Fatalf("delete = %d, want 204", code)
	}
}
