package ingress

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"slices"
	"strings"
	"testing"
	"time"
)

func pemString(typ string, der []byte) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: typ, Bytes: der}))
}

func TestValidateLibraryCertKeyAndFileFormats(t *testing.T) {
	now := time.Now()
	names := []string{"a.example.com"}
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	p256, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	p384, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	_, edKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rsaCert, rsaPKCS8 := selfSignedWithKey(t, rsaKey, names)
	ecCert, ecPKCS8 := selfSignedWithKey(t, p256, names)
	p384Cert, p384Key := selfSignedWithKey(t, p384, names)
	edCert, edPEM := selfSignedWithKey(t, edKey, names)
	sec1, err := x509.MarshalECPrivateKey(p256)
	if err != nil {
		t.Fatal(err)
	}
	legacy := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY",
		Headers: map[string]string{"Proc-Type": "4,ENCRYPTED", "DEK-Info": "AES-256-CBC,00"}, Bytes: []byte("x")}))
	crlf := func(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") }

	for _, c := range []struct{ name, cert, key, refusal string }{
		{"RSA PKCS#1 key", rsaCert, pemString("RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(rsaKey)), ""},
		{"RSA PKCS#8 key", rsaCert, rsaPKCS8, ""},
		{"SEC1 EC key", ecCert, pemString("EC PRIVATE KEY", sec1), ""},
		{"P-384", p384Cert, p384Key, ""},
		{"CRLF line endings", crlf(ecCert), crlf(ecPKCS8), ""},
		{"legacy encrypted key", rsaCert, legacy, "encrypted: decrypt it"},
		{"Ed25519", edCert, edPEM, "browsers cannot use Ed25519"},
	} {
		t.Run(c.name, func(t *testing.T) {
			v := ValidateLibraryCert(c.cert, c.key, now, 30, 10, nil)
			errs := strings.Join(v.Report.Errors, ";")
			if c.refusal == "" && !v.OK() {
				t.Fatalf("refused: %s", errs)
			}
			if c.refusal != "" && (v.OK() || !strings.Contains(errs, c.refusal)) {
				t.Fatalf("errors = %q, want %q", errs, c.refusal)
			}
		})
	}
}

func TestTLSLibraryStopsOrderingACoveredPreviewWildcard(t *testing.T) {
	ca := newTestCA(t)
	cert, key := ca.leaf(t, []string{"*.previews.example.com"}, time.Now().Add(-time.Hour), time.Now().AddDate(1, 0, 0))
	o := libraryRoutesOptions("127.0.0.1:9001", "pr-1.previews.example.com", "other.test")
	o.DNSProvider = CloudflareDNSProvider{Name: "cloudflare", APIToken: "test-token"}
	o.PreviewWildcard = PreviewWildcard{Domain: "previews.example.com", Hosts: []string{"pr-1.previews.example.com"}}
	subjects := func() []string {
		cfg, err := BuildRoutesConfig(o)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, p := range cfg.Apps.TLS.Automation.Policies {
			out = append(out, p.Subjects...)
		}
		return out
	}
	if !slices.Contains(subjects(), "*.previews.example.com") {
		t.Fatal("setup: no preview wildcard subject without a library certificate")
	}
	o.TLSLibrary = []LibraryCert{{ID: "c1", SANs: []string{"*.previews.example.com"}, NotAfter: time.Now().AddDate(1, 0, 0), CertPEM: cert, KeyPEM: key}}
	o.TLSLibrarySkipACME = true
	if got := subjects(); slices.Contains(got, "*.previews.example.com") || !slices.Contains(got, "other.test") {
		t.Fatalf("subjects = %v", got)
	}
}
