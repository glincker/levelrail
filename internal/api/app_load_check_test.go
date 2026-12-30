package api

import (
	"context"
	"encoding/pem"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/loadcheck"
	"github.com/glincker/levelrail/internal/store"
)

func TestLoadCheckDomainOnlyOwn(t *testing.T) {
	own := []string{"*.wild.example.test", "app.example.test"}
	tests := []struct{ wanted, want string }{
		{"", "app.example.test"},
		{"APP.example.test", "app.example.test"},
		{"other.example.test", ""},
		{"http://app.example.test/x", ""},
		{"*.wild.example.test", ""},
	}
	for _, tt := range tests {
		if got := loadCheckDomain(own, tt.wanted); got != tt.want {
			t.Errorf("loadCheckDomain(%q) = %q, want %q", tt.wanted, got, tt.want)
		}
	}
}

func TestStartLoadCheckRefusals(t *testing.T) {
	var hits atomic.Int32
	front := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer front.Close()
	port := front.Listener.Addr().(*net.TCPAddr).Port

	rt, db := newTestRouter(t)
	seedAppWithDomains(t, db, "web.loadcheck.test")
	cookie := loginTestSession(t, rt, db)
	t.Cleanup(func() { ingress.PublishRootOwners(nil, nil, nil) })

	route := []ingress.ProxyRoute{{Hosts: []string{"web.loadcheck.test"}, BackendDial: "127.0.0.1:1"}}
	start := func(owner string, httpPort int, wantCode string) {
		t.Helper()
		ingress.PublishRootOwners(route, map[string]string{"web.loadcheck.test": owner}, nil)
		rt.ingressBoundPorts = func() (int, int) { return httpPort, 0 }
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/load-check", "{}"))
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), wantCode) {
			t.Fatalf("status = %d %s, want 409 %s", rec.Code, rec.Body.String(), wantCode)
		}
	}

	start("other", port, "not_routed_to_app")

	slot, err := loadChecks.Reserve("elsewhere")
	if err != nil {
		t.Fatal(err)
	}
	start("web", port, "load_check_busy")
	slot.Release()
	if hits.Load() != 0 {
		t.Fatalf("refused starts sent %d requests", hits.Load())
	}

	// Unbound ingress, twice: the second answer proves the slot was given back.
	start("web", 0, "ingress_unavailable")
	start("web", 0, "ingress_unavailable")
}

func TestGetLoadCheckForgetsAnotherIncarnationAndAuditIsJSON(t *testing.T) {
	rt, db := newTestRouter(t)
	seedAppWithDomains(t, db, "web.loadcheck.test")
	cookie := loginTestSession(t, rt, db)

	slot, err := loadChecks.Reserve("web")
	if err != nil {
		t.Fatal(err)
	}
	target := loadcheck.Target{Scheme: "http", Domain: "web.loadcheck.test", DialAddr: "127.0.0.1:1", Still: func() bool { return false }}
	slot.Start("run", "earlier-app", loadcheck.NewClient(target), target, loadcheck.Limits{})

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/load-check", ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"state":"none"`) {
		t.Fatalf("status = %d %s, want state none", rec.Code, rec.Body.String())
	}

	var got store.AuditEntry
	rt.auditLog = captureLoadCheckAudit{AuditStore: rt.auditLog, got: &got}
	rt.auditLoadCheck(httptest.NewRequest(http.MethodPost, "/", nil), auditActionLoadCheckCancel, http.StatusNoContent,
		map[string]string{"app": "web"})
	if auditDetail(got.Detail) == nil {
		t.Fatalf("audit detail %q is not shown", got.Detail)
	}
}

type captureLoadCheckAudit struct {
	AuditStore
	got *store.AuditEntry
}

func (c captureLoadCheckAudit) SaveAuditEntry(_ context.Context, e store.AuditEntry) error {
	*c.got = e
	return nil
}

func TestLoadCheckTargetTrustsOnlyOwnInternalCA(t *testing.T) {
	front := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer front.Close()
	port := front.Listener.Addr().(*net.TCPAddr).Port

	rt, db := newTestRouter(t)
	rt.ingressBoundPorts = func() (int, int) { return 0, port }
	ctx := context.Background()

	if _, ok := rt.loadCheckTarget(ctx, "example.com"); ok {
		t.Fatal("an unknown certificate authority was trusted")
	}
	root := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: front.Certificate().Raw})
	if err := db.SaveCertStorageValue(ctx, internalCARootKey, root); err != nil {
		t.Fatal(err)
	}
	target, ok := rt.loadCheckTarget(ctx, "example.com")
	if !ok || target.Scheme != "https" || target.RootCAs == nil {
		t.Fatalf("target = %+v, ok = %v, want https with the internal root", target, ok)
	}
	if _, ok := rt.loadCheckTarget(ctx, "other.invalid"); ok {
		t.Fatal("a certificate for another name was accepted")
	}
}

func TestRunningLoadCheckStopsOnProtectionOrRevokedToken(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	seedAppWithDomains(t, db, "web.loadcheck.test")
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "tok-load", Name: "load", TokenHash: hashToken("tok-fake"), Abilities: []string{AbilityWrite}}); err != nil {
		t.Fatal(err)
	}
	still := func(unprotected bool) bool {
		return rt.loadCheckStill(ctx, "web", svc.Incarnation, store.PrincipalTypeToken, "tok-load", unprotected)()
	}
	if !still(true) {
		t.Fatal("live token on an unprotected app was stopped")
	}
	if err := db.SetAppProtection(ctx, "web", "release week", "ops"); err != nil {
		t.Fatal(err)
	}
	if still(true) {
		t.Fatal("run continued after the app was protected")
	}
	if !still(false) {
		t.Fatal("a confirmed run on a protected app was stopped")
	}
	if err := db.RevokeAPIToken(ctx, "tok-load"); err != nil {
		t.Fatal(err)
	}
	if still(false) {
		t.Fatal("run continued after its token was revoked")
	}
}

func TestStartLoadCheckRefusesClientCertDomain(t *testing.T) {
	rt, db := newTestRouter(t)
	seedAppWithDomains(t, db, "mtls.loadcheck.test")
	cookie := loginTestSession(t, rt, db)
	if err := db.SetDomainClientCert(t.Context(), "mtls.loadcheck.test", "saved ca"); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/load-check", "{}"))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "client_cert_required") {
		t.Fatalf("status = %d %s, want 409 client_cert_required", rec.Code, rec.Body)
	}
}
