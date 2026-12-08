package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestStatusMailLinksUseTheLiveStatusHost(t *testing.T) {
	rt, db, _ := newStatusRouter(t, 100)
	s, err := db.GetStatusPageSettings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	s.Enabled, s.CustomDomain = true, "shop.example.dev"
	if err := db.SaveStatusPageSettings(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if got := rt.statusMailBase(ctx); got == "https://shop.example.dev" {
		t.Fatalf("used the status host before it has a certificate: %q", got)
	}
	seedCertIssuer(t, db, "R11", time.Now().Add(-time.Hour), time.Now().Add(60*24*time.Hour))
	if got := rt.statusMailBase(ctx); got != "https://shop.example.dev" {
		t.Fatalf("base = %q", got)
	}
	in, err := db.GetIngressSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	in.PublicHTTPSPort = 8443
	if err := db.UpdateIngressSettings(ctx, in); err != nil {
		t.Fatal(err)
	}
	if got := rt.statusMailBase(ctx); got != "https://shop.example.dev:8443" {
		t.Fatalf("base with public port = %q", got)
	}
	h := rt.StatusHostHandler(http.NotFoundHandler())
	req := httptest.NewRequest(http.MethodGet, rt.unsubscribeURLAt("", "a@example.com"), nil)
	req.Host = "shop.example.dev"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code == http.StatusNotFound {
		t.Fatalf("unsubscribe on the status host = %d %s", rec.Code, rec.Body.String())
	}
}
