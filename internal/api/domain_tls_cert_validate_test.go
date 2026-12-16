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
)

func selfSignedPEMFor(t *testing.T, host string, notBefore time.Time) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: host},
		DNSNames: []string{host}, NotBefore: notBefore, NotAfter: notBefore.AddDate(1, 0, 0)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	kd, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kd}))
}

func TestHandleSetDomainTLSCert_Validation(t *testing.T) {
	rt, db := newTestRouterWithDomainTLSCertSecrets(t, newFakeDomainTLSCertSecrets())
	seedAppWithDomain(t, db)
	cookie := loginTestSession(t, rt, db)
	past := time.Now().Add(-time.Hour)

	for _, c := range []struct {
		name, host string
		notBefore  time.Time
		status     int
		want       string
	}{
		{"other host", "other.test", past, http.StatusBadRequest, "does not cover app.example.com"},
		{"not yet valid", "app.example.com", time.Now().Add(time.Hour), http.StatusBadRequest, "not valid yet"},
		{"self-signed wildcard", "*.example.com", past, http.StatusOK, "warnings"},
		{"oversized", "", past, http.StatusBadRequest, "larger than 256 KB"},
	} {
		t.Run(c.name, func(t *testing.T) {
			cert, key := strings.Repeat("x", maxTLSLibraryBody), "x"
			if c.host != "" {
				cert, key = selfSignedPEMFor(t, c.host, c.notBefore)
			}
			body, err := json.Marshal(map[string]string{"cert": cert, "key": key})
			if err != nil {
				t.Fatal(err)
			}
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/domains/app.example.com/tls-cert", string(body)))
			if rec.Code != c.status || !strings.Contains(rec.Body.String(), c.want) {
				t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
			}
		})
	}
}
