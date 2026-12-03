package api

import (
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

	"github.com/glincker/levelrail/internal/ingress"
)

func TestIngressCARoot(t *testing.T) {
	rt, db := newTestRouter(t)
	const path = "/api/v1/settings/ingress/ca-root"
	admin := loginTestSession(t, rt, db)
	get := func(cookie *http.Cookie) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, path, ""))
		return rec
	}
	assertRoutesRequireAuth(t, rt, []routeCase{{http.MethodGet, path}})
	reader := sessionCookieForTest(t, rt, storeUserWithAbilitiesForTest(t, db, "reader@levelrail.dev", []string{AbilityRead}).ID)
	if rec := get(reader); rec.Code != http.StatusForbidden {
		t.Fatalf("read only user = %d %s", rec.Code, rec.Body)
	}
	if rec := get(admin); rec.Code != http.StatusNotFound {
		t.Fatalf("no CA yet = %d %s", rec.Code, rec.Body)
	}

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Test Root"}, IsCA: true, BasicConstraintsValid: true,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	// A key appended to the stored value must never be echoed back.
	stored := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), keyPEM...)
	if err := db.SaveCertStorageValue(t.Context(), "pki/authorities/levelrail-ip-test/root.crt", stored); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveCertStorageValue(t.Context(), "pki/authorities/levelrail-ip-test/root.key", keyPEM); err != nil {
		t.Fatal(err)
	}

	if err := ingress.SaveIPHostingState(t.Context(), db, &ingress.IPHostingState{Mode: "lan", CAID: "levelrail-ip-test"}); err != nil {
		t.Fatal(err)
	}

	rec := get(admin)
	var res ingressCARootResource
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &res) != nil {
		t.Fatalf("get = %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "PRIVATE KEY") {
		t.Fatalf("response leaks a key: %s", rec.Body)
	}
	if res.Subject != "Test Root" || len(res.SHA256Fingerprint) != 95 || !strings.HasPrefix(res.Certificate, "-----BEGIN CERTIFICATE-----") {
		t.Fatalf("resource = %+v", res)
	}
}
