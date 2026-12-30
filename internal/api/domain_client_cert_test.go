package api

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestHandleSetDomainClientCert(t *testing.T) {
	rt, db := newTestRouter(t)
	seedAppWithDomain(t, db)
	cookie := loginTestSession(t, rt, db)
	const path = "/api/v1/apps/web/domains/app.example.com/client-certificate"
	send := func(bundle string) *httptest.ResponseRecorder {
		body, err := json.Marshal(setDomainClientCertRequest{CAPEM: bundle, Confirm: true})
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, path, string(body)))
		return rec
	}

	key := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("secretbytes")}))
	rec := send(key)
	if rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), "c2VjcmV0") {
		t.Fatalf("private key: status = %d, body = %s", rec.Code, rec.Body.String())
	}

	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	ca := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	rec = send(ca)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"required":true`) || strings.Contains(rec.Body.String(), "BEGIN") {
		t.Fatalf("set: status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

const clientCertTestPath = "/api/v1/apps/web/domains/app.example.com/client-certificate"

func testClientCA(t *testing.T) string {
	t.Helper()
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
}

func putClientCert(t *testing.T, rt *Router, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	return rec
}

func clientCertBody(t *testing.T, ca string, confirm bool) string {
	t.Helper()
	body, err := json.Marshal(setDomainClientCertRequest{CAPEM: ca, Confirm: confirm})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(body)
}

func requireNoClientCert(t *testing.T, db *store.DB) {
	t.Helper()
	if _, found, err := db.GetDomainClientCert(t.Context(), "app.example.com"); err != nil || found {
		t.Fatalf("saved = %v, err = %v, want nothing saved", found, err)
	}
}

func TestSetDomainClientCertNeedsConfirm(t *testing.T) {
	rt, db := newTestRouter(t)
	seedAppWithDomain(t, db)
	cookie := loginTestSession(t, rt, db)

	rec := putClientCert(t, rt, authedRequest(t, cookie, http.MethodPut, clientCertTestPath, clientCertBody(t, testClientCA(t), false)))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "confirm_required") || !strings.Contains(rec.Body.String(), "strict SNI") {
		t.Fatalf("status = %d %s, want 409 confirm_required", rec.Code, rec.Body)
	}
	requireNoClientCert(t, db)
}

func TestSetDomainClientCertRefusesAppOnlyGrant(t *testing.T) {
	rt, db := newTestRouter(t)
	seedAppWithDomain(t, db)
	ctx := t.Context()
	member := storeUserWithAbilitiesForTest(t, db, "member@example.com", []string{AbilityRead})
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_cc", Name: "cc", Document: `{"Statement":[{"Effect":"Allow","Action":["root"],"Resource":["app:web"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_cc", "pol_cc", store.PrincipalTypeUser, member.ID); err != nil {
		t.Fatal(err)
	}

	rec := putClientCert(t, rt, authedRequest(t, sessionCookieForTest(t, rt, member.ID), http.MethodPut, clientCertTestPath, clientCertBody(t, testClientCA(t), true)))
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "server-wide root") {
		t.Fatalf("status = %d %s, want 403", rec.Code, rec.Body)
	}
	requireNoClientCert(t, db)
}

func TestSetDomainClientCertRefusesWhenRenewalWouldStop(t *testing.T) {
	rt, db := newTestRouter(t)
	seedAppWithDomain(t, db)
	cookie := loginTestSession(t, rt, db)
	rt.SetDoctorIngressEdge(DoctorIngressEdge{SocketActivation: true})
	if err := db.UpdateIngressSettings(t.Context(), store.IngressSettings{ACMEEnabled: true}); err != nil {
		t.Fatal(err)
	}
	body := clientCertBody(t, testClientCA(t), true)

	rec := putClientCert(t, rt, authedRequest(t, cookie, http.MethodPut, clientCertTestPath, body))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "no longer renew") {
		t.Fatalf("status = %d %s, want 409", rec.Code, rec.Body)
	}
	requireNoClientCert(t, db)

	rt.SetDNS01ProviderCheck(func(context.Context) bool { return true })
	rt.SetDNS01HostCheck(func(context.Context, string) bool { return false })
	if rec = putClientCert(t, rt, authedRequest(t, cookie, http.MethodPut, clientCertTestPath, body)); rec.Code != http.StatusConflict {
		t.Fatalf("provider cannot order this host: status = %d %s, want 409", rec.Code, rec.Body)
	}

	rt.SetDoctorIngressEdge(DoctorIngressEdge{})
	if rec = putClientCert(t, rt, authedRequest(t, cookie, http.MethodPut, clientCertTestPath, body)); rec.Code != http.StatusOK {
		t.Fatalf("own sockets: status = %d %s, want 200", rec.Code, rec.Body)
	}
}

func TestSetDomainClientCertSaysPendingAndStoresOnlyCertificates(t *testing.T) {
	rt, db := newTestRouter(t)
	seedAppWithDomain(t, db)
	cookie := loginTestSession(t, rt, db)
	ca := testClientCA(t)

	rec := putClientCert(t, rt, authedRequest(t, cookie, http.MethodPut, clientCertTestPath, clientCertBody(t, "leading note\n"+ca+"\n\n", true)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"pending":true`) {
		t.Fatalf("status = %d %s, want 200 pending", rec.Code, rec.Body)
	}
	row, found, err := db.GetDomainClientCert(t.Context(), "app.example.com")
	if err != nil || !found || row.CAPEM != ca {
		t.Fatalf("stored = %q, found = %v, err = %v, want only the certificate", row.CAPEM, found, err)
	}
}
