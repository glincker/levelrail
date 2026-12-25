package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
)

func TestPreviewGuestLink_OpensOnlyItsPreview(t *testing.T) {
	f := newLoginGateFixture(t)
	ctx := context.Background()
	const base = "/api/v1/apps/web/previews/"
	for n, app := range map[int]string{7: "web-pr-7", 8: "web-pr-8"} {
		host := app + ".example.com"
		if err := f.db.SaveDesiredService(ctx, store.DesiredService{Name: app, Image: "img:v1", Port: 80, Domains: []string{host}}); err != nil {
			t.Fatal(err)
		}
		if err := f.db.SavePreviewEnvironment(ctx, store.PreviewEnvironment{ID: app, AppName: "web", PRNumber: n, PreviewAppID: app, Domain: host, Status: store.PreviewStatusActive}); err != nil {
			t.Fatal(err)
		}
	}
	do := func(method, path, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		f.rt.Handler().ServeHTTP(rec, authedRequest(t, f.cookie, method, path, body))
		if rec.Code != want {
			t.Fatalf("%s %s = %d %s, want %d", method, path, rec.Code, rec.Body.String(), want)
		}
		return rec
	}
	const body = `{"label":"Sam","expires_in":"24h"}`
	do(http.MethodPost, base+"7/guest-links", body, http.StatusConflict)
	if err := f.db.SetDomainBasicAuth(ctx, "web-pr-7.example.com", "preview"); err != nil {
		t.Fatal(err)
	}
	var link createGuestLinkResponse
	if err := json.Unmarshal(do(http.MethodPost, base+"7/guest-links", body, http.StatusCreated).Body.Bytes(), &link); err != nil {
		t.Fatal(err)
	}
	host, path := guestPath(t, link.URL)
	mode := map[string]string{ingress.GateHeaderMode: ingress.GateModePreviewGuest}

	if rec := f.check("web-pr-8.example.com", path, mode); rec.Code != http.StatusForbidden {
		t.Errorf("link on another preview = %d", rec.Code)
	}
	rec := f.check(host, path, mode)
	if rec.Code != http.StatusFound {
		t.Fatalf("exchange = %d %s", rec.Code, rec.Body.String())
	}
	sess := rec.Result().Cookies()[0]
	if rec := f.check(host, "/page", mode, sess); rec.Code != http.StatusOK {
		t.Fatalf("guest request = %d", rec.Code)
	}
	for _, h := range []string{"web-pr-8.example.com", testGateHost} {
		if rec := f.check(h, "/", mode, sess); rec.Code != http.StatusUnauthorized {
			t.Errorf("session on %s = %d", h, rec.Code)
		}
	}
	do(http.MethodDelete, base+"8/guest-links/"+link.ID, "", http.StatusNotFound)
	do(http.MethodDelete, base+"7/guest-links/"+link.ID, "", http.StatusNoContent)
	if rec := f.check(host, "/", mode, sess); rec.Code != http.StatusUnauthorized {
		t.Errorf("revoked session = %d", rec.Code)
	}
	assertRoutesRequireAuth(t, f.rt, []routeCase{{http.MethodGet, base + "7/guest-links"}, {http.MethodPost, base + "7/guest-links"}, {http.MethodDelete, base + "7/guest-links/x"}})
}

// racingGate removes the preview right before the link is saved.
type racingGate struct {
	GateStore
	before func()
}

func (g racingGate) CreateGuestLink(ctx context.Context, l store.GuestLink) error {
	g.before()
	return g.GateStore.CreateGuestLink(ctx, l)
}

func TestPreviewGuestLink_CreateLosesToTeardown(t *testing.T) {
	f := newLoginGateFixture(t)
	ctx := context.Background()
	const app, host = "web-pr-7", "web-pr-7.example.com"
	open := func(id string) {
		t.Helper()
		if err := f.db.SaveDesiredService(ctx, store.DesiredService{Name: app, Image: "img:v1", Port: 80, Domains: []string{host}}); err != nil {
			t.Fatal(err)
		}
		if err := f.db.SavePreviewEnvironment(ctx, store.PreviewEnvironment{ID: id, AppName: "web", PRNumber: 7, PreviewAppID: app, Domain: host, Status: store.PreviewStatusActive}); err != nil {
			t.Fatal(err)
		}
	}
	open("first")
	if err := f.db.SetDomainBasicAuth(ctx, host, "preview"); err != nil {
		t.Fatal(err)
	}
	f.rt.gate = racingGate{GateStore: f.rt.gate, before: func() {
		if err := f.db.DeleteDesiredService(ctx, app); err != nil {
			t.Error(err)
		}
		if err := f.db.DeletePreviewEnvironment(ctx, "first"); err != nil {
			t.Error(err)
		}
	}}
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, authedRequest(t, f.cookie, http.MethodPost, "/api/v1/apps/web/previews/7/guest-links", `{"label":"Sam","expires_in":"24h"}`))
	if rec.Code != http.StatusConflict {
		t.Errorf("create during teardown = %d %s, want 409", rec.Code, rec.Body.String())
	}
	open("reopened")
	if links, err := f.db.ListGuestLinks(ctx, app); err != nil || len(links) != 0 {
		t.Errorf("links after reopen = %+v, %v, want none", links, err)
	}
}
