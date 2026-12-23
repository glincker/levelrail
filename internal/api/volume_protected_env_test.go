package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func protectAppEnvironment(t *testing.T, f *wipeFixture) {
	t.Helper()
	ctx := context.Background()
	if err := f.db.SaveEnvironment(ctx, store.Environment{ID: "env_prot_gate", ProjectID: projA, Name: "production", Protected: true, CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.SetServiceEnvironment(ctx, appA, "env_prot_gate"); err != nil {
		t.Fatal(err)
	}
}

func TestVolumeImportRefusedInProtectedEnvironment(t *testing.T) {
	f := newWipeFixture(t)
	f.rt.execRuntime = func(string) (docker.Runtime, error) { return routedConnector{}, nil }
	protectAppEnvironment(t, f)
	rec := httptest.NewRecorder()
	req := authedRequest(t, f.cookies[store.TeamRoleOwner], http.MethodPost, "/api/v1/apps/"+appA+"/volumes/data/import", "x")
	f.rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "protected environment") {
		t.Fatalf("status = %d, body = %s, want 409 protected environment", rec.Code, rec.Body.String())
	}
}

func TestDeleteAppRefusedInProtectedEnvironment(t *testing.T) {
	f := newWipeFixture(t)
	protectAppEnvironment(t, f)
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, authedRequest(t, f.cookies[store.TeamRoleOwner], http.MethodDelete, "/api/v1/apps/"+appA, ""))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "protected environment") {
		t.Fatalf("status = %d, body = %s, want 409 protected environment", rec.Code, rec.Body.String())
	}
	if _, err := f.db.GetDesiredService(context.Background(), appA); err != nil {
		t.Fatalf("a refused delete removed the app: %v", err)
	}
}

func TestVolumeWipeConcurrentRequestsShareOneGrant(t *testing.T) {
	f := newWipeFixture(t)
	f.grant(appA)
	const n = 8
	codes := make(chan int, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes <- f.wipe(t, appA, "data", `{"confirm_name":"data"}`).Code
		}()
	}
	wg.Wait()
	close(codes)
	ok := 0
	for c := range codes {
		if c == http.StatusOK {
			ok++
		}
	}
	if ok != 1 {
		t.Fatalf("%d wipes passed on one grant, want exactly 1", ok)
	}
	if len(f.rm.removed) != 1 {
		t.Fatalf("removed %v, want one volume", f.rm.removed)
	}
}

func TestDeleteAppInProtectedEnvironmentIsHeldWhenProjectOptedIn(t *testing.T) {
	f := newWipeFixture(t)
	protectAppEnvironment(t, f)
	enableRiskyProjects(t, f.rt, `["`+projA+`"]`)
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, authedRequest(t, f.cookies[store.TeamRoleOwner], http.MethodDelete, "/api/v1/apps/"+appA, ""))
	if rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), "pending_approval") {
		t.Fatalf("status = %d, body = %s, want 202 with a pending approval", rec.Code, rec.Body.String())
	}
}

func TestBulkDeleteSkipsProtectedEnvironmentApps(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedProtectedDeployFixture(t, db)
	seedScheduledTaskApp(t, db, "plain")
	code, resp := bulkCall(t, rt, cookie, `{"action":"delete","names":["web","plain"],"confirm_names":["web","plain"]}`)
	if code != http.StatusMultiStatus || resp.Counts[bulkStatusSkipped] != 1 || resp.Counts[bulkStatusOK] != 1 {
		t.Fatalf("bulk delete = %d %+v, want one skipped and one deleted", code, resp)
	}
	if _, err := db.GetDesiredService(context.Background(), "web"); err != nil {
		t.Fatalf("the protected environment app was deleted: %v", err)
	}
}

func TestComposeDownRefusedWhenAMemberIsInAProtectedEnvironment(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedProtectedDeployFixture(t, db)
	rt.appGroups = &fakeGroupLister{services: []store.DesiredService{{Name: "web"}}}
	rec := httptest.NewRecorder()
	req := authedRequest(t, cookie, http.MethodDelete, "/api/v1/apps/stack/compose?volumes=true", "")
	req.SetPathValue("name", "stack")
	rt.handleComposeDown(rec, req)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "protected environment") {
		t.Fatalf("status = %d, body = %s, want 409 protected environment", rec.Code, rec.Body.String())
	}
}
