package mailcert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"testing"
	"time"
)

func issuedPEM(t *testing.T, name, issuer string, notAfter time.Time) []byte {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: issuer}, IsCA: true, BasicConstraintsValid: true}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: name}, DNSNames: []string{name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: notAfter}
	der, err := x509.CreateCertificate(rand.Reader, leaf, ca, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func TestChooseTakesTheLongestTrustedCertificateOnly(t *testing.T) {
	const host = "mail.example.test"
	now := time.Now()
	stored := []Stored{
		{"certificates/acme-staging-v02/mail.example.test/mail.example.test.crt", issuedPEM(t, host, "Real CA", now.Add(900*time.Hour))},
		{"certificates/local/mail.example.test/mail.example.test.crt", issuedPEM(t, host, "Local", now.Add(800*time.Hour))},
		{"certificates/a/mail.example.test/mail.example.test.crt", issuedPEM(t, host, "Real CA", now.Add(100*time.Hour))},
		{"certificates/b/wildcard_.example.test/wildcard_.example.test.crt", issuedPEM(t, "*.example.test", "Real CA", now.Add(200*time.Hour))},
		{"certificates/a/other.example.test/other.example.test.crt", issuedPEM(t, "other.example.test", "Real CA", now.Add(700*time.Hour))},
		{"certificates/c/mail.example.test/mail.example.test.crt", issuedPEM(t, host, "Real CA", now.Add(-time.Minute))},
	}
	trusted := func(name, _ string) bool { return name == "Real CA" }
	got, info, ok := Choose(stored, host, now, trusted)
	if !ok || got.StorageKey != stored[2].StorageKey || info.SHA256 == "" {
		t.Fatalf("chose %q, %v", got.StorageKey, ok)
	}
	if _, _, ok := Choose(stored[:2], host, now, trusted); ok {
		t.Fatal("a staging or internal certificate was chosen")
	}
	if _, _, ok := Choose(stored[3:4], host, now, trusted); ok {
		t.Fatal("a wildcard certificate was chosen, its key would open the whole domain")
	}
}

func TestRetryWaitGrowsAndWindowOpensNext(t *testing.T) {
	if a, b, c := RetryWait(time.Minute, time.Hour, 1), RetryWait(time.Minute, time.Hour, 3), RetryWait(time.Minute, time.Hour, 50); a != time.Minute || b != 4*time.Minute || c != time.Hour {
		t.Fatalf("waits = %v %v %v", a, b, c)
	}
	now := time.Now()
	if !Waiting(now.Add(time.Minute), now, time.Hour) || Waiting(now.Add(-time.Minute), now, time.Hour) || Waiting(now.Add(48*time.Hour), now, time.Hour) {
		t.Fatal("only a wait inside the limit counts")
	}
	w, err := ParseWindow("02:00-03:00")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	if got := w.Next(at); !got.Equal(time.Date(2026, 5, 2, 2, 0, 0, 0, time.UTC)) {
		t.Fatalf("next = %v", got)
	}
	if got := (Window{}).Next(at); !got.Equal(at) {
		t.Fatalf("no window = %v", got)
	}
}
