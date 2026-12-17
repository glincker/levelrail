package ingress

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
	"time"
)

// Mirrors `openssl req -x509` defaults: self-signed, CA:TRUE, with host names.
func TestValidateLibraryCertAcceptsOpensslDefaultSelfSigned(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "*.home.lan"},
		DNSNames: []string{"*.home.lan", "home.lan"}, NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(1, 0, 0),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	kd, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	keyPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kd}))

	v := ValidateLibraryCert(certPEM, keyPEM, now, 30, 10, nil)
	if !v.OK() {
		t.Fatalf("self-signed CA:TRUE certificate with host names refused: %v", v.Report.Errors)
	}
	if !strings.Contains(strings.Join(v.Report.Warnings, ";"), "self-signed") {
		t.Fatalf("missing self-signed warning: %v", v.Report.Warnings)
	}
}
