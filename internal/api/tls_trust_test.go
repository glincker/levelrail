package api

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/netguard"
)

func tlsTrustTestPEM(t *testing.T, isCA bool) string {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "Corp Root"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour), IsCA: isCA, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func TestTLSTrustAnchorsLifecycle(t *testing.T) {
	t.Cleanup(func() { _, _ = netguard.DefaultTrust.Set(nil) })
	rt, db := newTestRouter(t)
	bootstrapTestAdmin(t, db)
	cookie := loginTestSession(t, rt, db)
	do := func(c *http.Cookie, method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, c, method, path, body))
		return rec
	}
	body := func(pemText string, dry bool) string {
		b, _ := json.Marshal(addTLSTrustRequest{Name: "corp", PEM: pemText, DryRun: dry})
		return string(b)
	}
	ca := tlsTrustTestPEM(t, true)

	if rec := do(cookie, http.MethodPost, "/api/v1/tls/trust", body(tlsTrustTestPEM(t, false), false)); rec.Code != http.StatusBadRequest {
		t.Fatalf("non CA cert = %d, want 400", rec.Code)
	}
	if rec := do(cookie, http.MethodPost, "/api/v1/tls/trust", body(ca, true)); rec.Code != http.StatusOK || netguard.DefaultTrust.Count() != 0 {
		t.Fatalf("dry run = %d, count %d; must write nothing", rec.Code, netguard.DefaultTrust.Count())
	}
	rec := do(cookie, http.MethodPost, "/api/v1/tls/trust", body(ca, false))
	if rec.Code != http.StatusCreated {
		t.Fatalf("add = %d %s", rec.Code, rec.Body.String())
	}
	var added addTLSTrustResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &added)
	if len(added.Warnings) != 1 {
		t.Fatalf("a CA without name constraints must carry a warning, got %v", added.Warnings)
	}
	bad, _ := json.Marshal(addTLSTrustRequest{Name: "bad\nname", PEM: ca, DryRun: true})
	if rec := do(cookie, http.MethodPost, "/api/v1/tls/trust", string(bad)); rec.Code != http.StatusBadRequest {
		t.Fatalf("control character name = %d, want 400", rec.Code)
	}
	if netguard.DefaultTrust.Count() != 1 {
		t.Fatal("the pool must be swapped right after the add")
	}
	if rec := do(cookie, http.MethodPost, "/api/v1/tls/trust", body(ca, false)); rec.Code != http.StatusConflict {
		t.Fatalf("duplicate = %d, want 409", rec.Code)
	}

	reader := storeUserWithAbilitiesForTest(t, db, "reader@example.com", []string{AbilityRead, AbilityWrite})
	readerCookie := sessionCookieForTest(t, rt, reader.ID)
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/tls/trust", ""},
		{http.MethodPost, "/api/v1/tls/trust", body(ca, true)},
		{http.MethodDelete, "/api/v1/tls/trust/" + added.Anchor.ID, ""},
	} {
		if rec := do(readerCookie, c.method, c.path, c.body); rec.Code != http.StatusForbidden {
			t.Fatalf("%s %s as non root = %d, want 403", c.method, c.path, rec.Code)
		}
	}
	if rec := do(readerCookie, http.MethodGet, "/api/v1/tls/trust/bundle.pem", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("bundle with plain read = %d, want 403", rec.Code)
	}
	sensitive := storeUserWithAbilitiesForTest(t, db, "sensitive@example.com", []string{AbilityRead, AbilityReadSensitive})
	rec = do(sessionCookieForTest(t, rt, sensitive.ID), http.MethodGet, "/api/v1/tls/trust/bundle.pem", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), strings.TrimSpace(ca)) {
		t.Fatalf("bundle = %d, must serve the anchor", rec.Code)
	}

	if rec := do(cookie, http.MethodDelete, "/api/v1/tls/trust/"+added.Anchor.ID, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d", rec.Code)
	}
	if netguard.DefaultTrust.Count() != 0 {
		t.Fatal("a delete must swap the anchor out")
	}
	entries, err := db.ListAuditEntries(context.Background(), 100, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, e := range entries {
		seen[e.Method+" "+e.Path] = true
		if e.Action == "tls.trust.added" && strings.Contains(e.Detail, added.Anchor.Fingerprint) {
			seen["fingerprint"] = true
		}
	}
	if !seen["fingerprint"] {
		t.Fatal("the add must record the fingerprint in the audit detail")
	}
	if !seen["POST /api/v1/tls/trust"] || !seen["DELETE /api/v1/tls/trust/"+added.Anchor.ID] {
		t.Fatalf("add and delete must be audited, got %v", seen)
	}
}
