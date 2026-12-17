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
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/kit/netguard"
)

func TestTLSLibraryValidateTrustsATrustStoreCA(t *testing.T) {
	t.Cleanup(func() { _, _ = netguard.DefaultTrust.Set(nil) })
	rt, db := newTestRouterWithDomainTLSCertSecrets(t, newFakeDomainTLSCertSecrets())
	cookie := loginTestSession(t, rt, db)
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	caTpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Private Root"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(1, 0, 0), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	caDER, err := x509.CreateCertificate(rand.Reader, caTpl, caTpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	leafKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	leafTpl := &x509.Certificate{SerialNumber: big.NewInt(2), DNSNames: []string{"a.example.com"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(0, 6, 0), ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTpl, caTpl, &leafKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	kd, _ := x509.MarshalPKCS8PrivateKey(leafKey)
	body := libraryBody(t, map[string]any{
		"cert": string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER})),
		"key":  string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kd})),
	})
	trusted := func() bool {
		rec := tlsLibraryDo(t, rt, cookie, http.MethodPost, "/api/v1/tls/library/validate", body)
		var got tlsLibraryValidationResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || !got.Valid {
			t.Fatalf("validate = %d %s", rec.Code, rec.Body.String())
		}
		return got.Report.Trusted
	}
	if trusted() {
		t.Fatal("an unknown CA must not be trusted")
	}
	if _, err := netguard.DefaultTrust.Set(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})); err != nil {
		t.Fatal(err)
	}
	if !trusted() {
		t.Fatal("a CA in the trust store must count as trusted")
	}
}

func TestTLSLibraryCoverageUsesPunycodeHosts(t *testing.T) {
	rt, db := newTestRouterWithDomainTLSCertSecrets(t, newFakeDomainTLSCertSecrets())
	seedAppWithDomains(t, db, "bücher.example.com")
	cookie := loginTestSession(t, rt, db)
	certPEM, keyPEM := genLibraryPair(t, []string{"*.example.com"}, time.Now().Add(-time.Hour), time.Now().AddDate(0, 6, 0))
	rec := tlsLibraryDo(t, rt, cookie, http.MethodPost, "/api/v1/tls/library", libraryBody(t, map[string]any{"cert": certPEM, "key": keyPEM}))
	var c tlsLibraryCertResource
	_ = json.Unmarshal(rec.Body.Bytes(), &c)
	if rec.Code != http.StatusCreated || strings.Join(c.ServedHosts, ",") != "xn--bcher-kva.example.com" {
		t.Fatalf("add = %d, served %v", rec.Code, c.ServedHosts)
	}
}
