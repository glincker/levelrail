package ingress

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"slices"
	"testing"
	"time"

	"github.com/caddyserver/caddy/v2/modules/caddytls"
)

func testCAPEM(t *testing.T, isCA bool) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		BasicConstraintsValid: true,
		IsCA:                  isCA,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func TestParseClientCA(t *testing.T) {
	ca := testCAPEM(t, true)
	keyBlock := string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: []byte("x")}))
	tests := []struct {
		name string
		in   string
		ok   bool
	}{
		{"one CA", ca, true},
		{"two CAs", ca + testCAPEM(t, true), true},
		{"leaf certificate", testCAPEM(t, false), false},
		{"with a private key", ca + keyBlock, false},
		{"trailing text", ca + "hello", false},
		{"empty", "", false},
	}
	for _, tt := range tests {
		if _, err := ParseClientCA(tt.in); (err == nil) != tt.ok {
			t.Errorf("%s: err = %v, want ok = %v", tt.name, err, tt.ok)
		}
	}
}

func TestBuildRoutesConfig_ClientCert(t *testing.T) {
	ca, err := ParseClientCA(testCAPEM(t, true))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	hardening := DefaultHardening()
	hardening.TLSMinVersion = "1.3"
	opts := RoutesOptions{
		ServerName:  "main",
		ListenAddr:  ":8443",
		HTTPPort:    8080,
		PlainHTTP:   true,
		TLS:         true,
		ACMEEnabled: true,
		Hardening:   &hardening,
		Routes: []ProxyRoute{
			{Hosts: []string{"secret.example.com"}, BackendDial: "127.0.0.1:1"},
			{Hosts: []string{"open.example.com"}, BackendDial: "127.0.0.1:2"},
		},
		ClientCerts: map[string][]string{"secret.example.com": ca.DER},
	}
	cfg, err := BuildRoutesConfig(opts)
	if err != nil {
		t.Fatalf("build: %v", err)
	}

	first := cfg.Apps.HTTP.Servers["main"].TLSConnectionPolicies[0]
	if first.Match == nil || !slices.Equal(first.Match.SNI, []string{"secret.example.com"}) ||
		first.ClientAuthentication == nil || first.ClientAuthentication.Mode != "require_and_verify" || first.ProtocolMin != "tls1.3" {
		t.Fatalf("first policy = %+v", first)
	}
	raw, err := json.Marshal(first.ClientAuthentication)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&caddytls.ClientAuthentication{}); err != nil {
		t.Fatalf("caddy rejects client_authentication: %v", err)
	}

	plain := cfg.Apps.HTTP.Servers["main-plain"].Routes[0]
	if !slices.Equal(plain.Match[0].Host, []string{"secret.example.com"}) {
		t.Fatalf("plain listener serves the protected host: %+v", plain)
	}

	for _, p := range cfg.Apps.TLS.Automation.Policies {
		for _, issuer := range p.Issuers {
			acme, ok := issuer.(ACMEIssuer)
			if !ok {
				continue
			}
			off := acme.Challenges != nil && acme.Challenges.TLSALPN != nil && acme.Challenges.TLSALPN.Disabled
			if off != slices.Contains(p.Subjects, "secret.example.com") {
				t.Errorf("subjects %v: tls-alpn disabled = %v", p.Subjects, off)
			}
		}
	}

	opts.ClientCerts = map[string][]string{"secret.example.com": nil}
	cfg, err = BuildRoutesConfig(opts)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	denied := cfg.Apps.HTTP.Servers["main"].Routes[0]
	if !slices.Equal(denied.Match[0].Host, []string{"secret.example.com"}) {
		t.Fatalf("unreadable CA leaves the host open: %+v", denied)
	}
}
