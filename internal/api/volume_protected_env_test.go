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
}
