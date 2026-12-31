package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/takeover"
	"github.com/glincker/levelrail/internal/tokenhash"
)

const appKeyBase = "/api/v1/apps/web/domains/" + testGateHost

type appKeyFixture struct {
	t      *testing.T
	rt     *Router
	db     *store.DB
	cookie *http.Cookie
}

func newAppKeyFixture(t *testing.T) *appKeyFixture {
	t.Helper()
	rt, db := newTestRouter(t)
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{
		Name: "web", Image: "img:v1", Port: 8080, Domains: []string{testGateHost, "other.example.com"},
	}); err != nil {
		t.Fatal(err)
	}
	cookie := loginTestSession(t, rt, db)
	rt.SetGate(testGateSecret, DefaultGateSettings())
	return &appKeyFixture{t: t, rt: rt, db: db, cookie: cookie}
}

func (f *appKeyFixture) do(method, path, body string, want int) *httptest.ResponseRecorder {
	f.t.Helper()
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, authedRequest(f.t, f.cookie, method, path, body))
	if rec.Code != want {
		f.t.Fatalf("%s %s = %d %s, want %d", method, path, rec.Code, rec.Body.String(), want)
	}
	return rec
}

func (f *appKeyFixture) create(body string) createdDomainAPIKeyResource {
	f.t.Helper()
	rec := f.do(http.MethodPost, appKeyBase+"/api-keys", body, http.StatusCreated)
	var out createdDomainAPIKeyResource
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		f.t.Fatal(err)
	}
	return out
}

func (f *appKeyFixture) enable() {
	f.t.Helper()
	f.do(http.MethodPut, appKeyBase+"/key-gate", `{"enabled":true,"confirm":true}`, http.StatusOK)
}

func (f *appKeyFixture) check(host, proto, key string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/gate/check", nil)
	req.Header.Set(ingress.GateHeaderSecret, testGateSecret)
	req.Header.Set(ingress.GateHeaderMode, ingress.GateModeAppKey)
	req.Header.Set(ingress.GateHeaderHost, host)
	req.Header.Set(ingress.GateHeaderProto, proto)
	req.Header.Set("X-Forwarded-Uri", "/")
	// A fixed id keeps refusal bodies comparable byte for byte.
	req.Header.Set("X-Request-Id", "req_test")
	if key != "" {
		req.Header.Set("X-API-Key", key)
	}
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, req)
	return rec
}

func TestAppKeyGateNeedsConfirmWithoutKeys(t *testing.T) {
	f := newAppKeyFixture(t)
	rec := f.do(http.MethodPut, appKeyBase+"/key-gate", `{"enabled":true}`, http.StatusConflict)
	if !strings.Contains(rec.Body.String(), "confirm_required") {
		t.Fatalf("body = %s", rec.Body.String())
	}
	f.do(http.MethodPut, appKeyBase+"/key-gate", `{"enabled":true,"header_name":"Cookie","confirm":true}`, http.StatusBadRequest)
	f.enable()
}

func TestAppKeyCheck(t *testing.T) {
	f := newAppKeyFixture(t)
	good := f.create(`{"name":"ci","rpm":2}`)
	revoked := f.create(`{"name":"gone"}`)
	f.do(http.MethodDelete, appKeyBase+"/api-keys/"+revoked.ID, "", http.StatusNoContent)
	past := time.Now().Add(-time.Minute)
	if err := f.db.CreateDomainAPIKey(context.Background(), store.DomainAPIKey{
		ID: "expired", Domain: testGateHost, Name: "old", KeyHash: tokenhash.Sum("ak_old"), CreatedAt: past, ExpiresAt: &past,
	}, 100); err != nil {
		t.Fatal(err)
	}
	f.enable()

	ok := f.check(testGateHost, "https", good.APIKey)
	if ok.Code != http.StatusOK || ok.Header().Get(appKeyIDHeader) != good.ID || ok.Header().Get(appKeyNameHeader) != "ci" {
		t.Fatalf("good key = %d %v", ok.Code, ok.Header())
	}

	missing := f.check(testGateHost, "https", "")
	for name, key := range map[string]string{"wrong": "ak_nope", "expired": "ak_old", "revoked": revoked.APIKey} {
		rec := f.check(testGateHost, "https", key)
		if rec.Code != http.StatusUnauthorized || rec.Body.String() != missing.Body.String() {
			t.Fatalf("%s = %d %s, want the missing-key answer", name, rec.Code, rec.Body.String())
		}
		if rec.Header().Get(appKeyIDHeader) != "" {
			t.Fatalf("%s: refusal carries a key id", name)
		}
	}
	if rec := f.check(testGateHost, "http", good.APIKey); rec.Code == http.StatusOK {
		t.Fatal("a key was accepted over plain HTTP")
	}

	f.do(http.MethodPut, "/api/v1/apps/web/domains/other.example.com/key-gate", `{"enabled":true,"confirm":true}`, http.StatusOK)
	if rec := f.check("other.example.com", "https", good.APIKey); rec.Code != http.StatusUnauthorized || rec.Body.String() != missing.Body.String() {
		t.Fatalf("key of another domain = %d %s", rec.Code, rec.Body.String())
	}

	f.check(testGateHost, "https", good.APIKey)
	limited := f.check(testGateHost, "https", good.APIKey)
	if limited.Code != http.StatusTooManyRequests || limited.Header().Get("Retry-After") == "" {
		t.Fatalf("over the limit = %d %v", limited.Code, limited.Header())
	}
}

type failingAppKeyStore struct{ DomainAPIKeyStore }

func (failingAppKeyStore) GetDomainKeyGate(context.Context, string) (store.DomainKeyGate, bool, error) {
	return store.DomainKeyGate{}, false, errors.New("store down")
}

func TestAppKeyCheckRefusesOnStoreError(t *testing.T) {
	f := newAppKeyFixture(t)
	k := f.create(`{"name":"ci"}`)
	f.enable()
	f.rt.appKeys = failingAppKeyStore{f.rt.appKeys}
	if rec := f.check(testGateHost, "https", k.APIKey); rec.Code < 500 {
		t.Fatalf("store error = %d, want a refusal", rec.Code)
	}
}

func TestAppKeyIsShownOnceAndAudited(t *testing.T) {
	f := newAppKeyFixture(t)
	k := f.create(`{"name":"ci"}`)
	list := f.do(http.MethodGet, appKeyBase+"/api-keys", "", http.StatusOK).Body.String()
	if strings.Contains(list, k.APIKey) || strings.Contains(list, tokenhash.Sum(k.APIKey)) {
		t.Fatalf("list exposes key material: %s", list)
	}
	rec := f.do(http.MethodPost, appKeyBase+"/api-keys/"+k.ID+"/rotate", "", http.StatusOK)
	var next createdDomainAPIKeyResource
	if err := json.Unmarshal(rec.Body.Bytes(), &next); err != nil {
		t.Fatal(err)
	}
	if next.APIKey == "" || next.APIKey == k.APIKey || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("rotate = %+v %v", next, rec.Header())
	}
	entries, err := f.db.ListAuditEntries(context.Background(), 100, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		for _, secret := range []string{k.APIKey, next.APIKey, tokenhash.Sum(k.APIKey)} {
			if strings.Contains(e.Detail+e.Path, secret) {
				t.Fatalf("audit row %s carries key material", e.Path)
			}
		}
	}
}

func TestAppKeyGateBlocksUpstreamTLS(t *testing.T) {
	f := newAppKeyFixture(t)
	const path, on = "/api/v1/settings/ingress", `{"tls_terminated_upstream":true}`
	f.enable()
	if rec := f.do(http.MethodPut, path, on, http.StatusConflict); !strings.Contains(rec.Body.String(), proxyCodeKeyGate) {
		t.Fatalf("body = %s", rec.Body.String())
	}
	if s, err := f.db.GetIngressSettings(t.Context()); err != nil || s.TLSTerminatedUpstream {
		t.Fatalf("settings = %+v, %v; want them unchanged", s, err)
	}
	f.do(http.MethodDelete, appKeyBase+"/key-gate", "", http.StatusOK)
	f.do(http.MethodPut, path, on, http.StatusOK)
}

func TestAppKeyGateBlocksTakeoverUpstreamTLS(t *testing.T) {
	f := newAppKeyFixture(t)
	f.enable()
	err := takeoverSettings{rt: f.rt}.SetTLS(t.Context(), takeover.TLSSettings{TerminatedUpstream: true})
	if err == nil || !strings.Contains(err.Error(), proxyCodeKeyGate) {
		t.Fatalf("err = %v", err)
	}
	if s, err := f.db.GetIngressSettings(t.Context()); err != nil || s.TLSTerminatedUpstream {
		t.Fatalf("settings = %+v, %v; want them unchanged", s, err)
	}
}

func TestAppKeyGateClearIsAudited(t *testing.T) {
	f := newAppKeyFixture(t)
	f.enable()
	f.do(http.MethodDelete, appKeyBase+"/key-gate", "", http.StatusOK)
	entries, err := f.db.ListAuditEntries(t.Context(), 100, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Path, "/key-gate") && strings.Contains(e.Detail, "enabled") && strings.Contains(e.Detail, "false") {
			return
		}
	}
	t.Fatalf("no audit row says the gate was turned off: %+v", entries)
}
