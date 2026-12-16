package ingress

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"slices"
	"strings"
	"testing"
	"time"
)

func selfSignedWithKey(t *testing.T, key crypto.Signer, names []string) (string, string) {
	t.Helper()
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(9), DNSNames: names,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(1, 0, 0)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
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

func TestValidateLibraryCertRefusals(t *testing.T) {
	ca := newTestCA(t)
	now := time.Now()
	good, goodKey := ca.leaf(t, []string{"a.example.com"}, now.Add(-time.Hour), now.AddDate(0, 6, 0))
	future, futureKey := ca.leaf(t, []string{"a.example.com"}, now.AddDate(0, 0, 2), now.AddDate(0, 6, 0))
	encrypted := string(pem.EncodeToMemory(&pem.Block{Type: "ENCRYPTED PRIVATE KEY", Bytes: []byte("x")}))
	garbled := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("not a key")}))
	rsaKey, err := rsa.GenerateKey(rand.Reader, 1024) //nolint:gosec // weak on purpose, the validator must refuse it
	if err != nil {
		t.Fatal(err)
	}
	weakRSA, weakRSAKey := selfSignedWithKey(t, rsaKey, []string{"a.example.com"})
	ecKey, err := ecdsa.GenerateKey(elliptic.P224(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	weakEC, weakECKey := selfSignedWithKey(t, ecKey, []string{"a.example.com"})
	okKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	noSAN, noSANKey := selfSignedWithKey(t, okKey, nil)
	cut := ca.pem[:len(ca.pem)/2]

	for _, c := range []struct{ name, cert, key, want string }{
		{"empty certificate", "", goodKey, "no certificate found"},
		{"missing key", good, "", "no private key found"},
		{"certificate pasted as key", good, good, "no private key found"},
		{"encrypted key", good, encrypted, "encrypted"},
		{"unparsable key", good, garbled, "could not be parsed"},
		{"not yet valid", future, futureKey, "not valid yet"},
		{"weak RSA", weakRSA, weakRSAKey, "RSA key is 1024 bits"},
		{"weak curve", weakEC, weakECKey, "ECDSA curve is 224 bits"},
		{"no DNS names", noSAN, noSANKey, "names no DNS host"},
		{"cut off intermediate", good + cut, goodKey, "damaged or cut off"},
		{"corrupt intermediate", good + string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("junk")})), goodKey, "damaged or cut off"},
	} {
		t.Run(c.name, func(t *testing.T) {
			v := ValidateLibraryCert(c.cert, c.key, now, 30, 10, nil)
			if v.OK() || !strings.Contains(strings.Join(v.Report.Errors, ";"), c.want) {
				t.Fatalf("errors = %v, want %q", v.Report.Errors, c.want)
			}
		})
	}
}

func TestValidateLibraryCertRepairsChain(t *testing.T) {
	ca := newTestCA(t)
	now := time.Now()
	good, goodKey := ca.leaf(t, []string{"a.example.com"}, now.Add(-time.Hour), now.AddDate(0, 6, 0))

	// The full chain pasted into both the certificate and the chain field.
	v := ValidateLibraryCert(good+ca.pem+"\n"+ca.pem+good, goodKey, now, 30, 10, nil)
	if !v.OK() || v.Report.ChainLength != 2 || len(parseCertBlocks(v.ChainPEM)) != 2 {
		t.Fatalf("repeated certificates must be served once: %+v", v.Report)
	}

	ecParams := string(pem.EncodeToMemory(&pem.Block{Type: "EC PARAMETERS", Bytes: []byte{6, 0}}))
	if v := ValidateLibraryCert(good, ecParams+goodKey, now, 30, 10, nil); !v.OK() {
		t.Fatalf("a key file with an EC PARAMETERS block must load: %v", v.Report.Errors)
	}
}

func TestCoversIDNAndCase(t *testing.T) {
	for _, c := range []struct {
		san, host string
		want      bool
	}{
		{"xn--bcher-kva.example", "XN--BCHER-KVA.Example.", true},
		{"*.XN--BCHER-KVA.example", "shop.xn--bcher-kva.example", true},
		// Hosts reach the ingress in punycode; a Unicode spelling is a different name.
		{"xn--bcher-kva.example", "bücher.example", false},
		{"*.example.com", ".example.com", false},
		{"*.example.com", "a.b.example.com", false},
		{"*.a.example.com", "x.example.com", false},
		{"", "example.com", false},
	} {
		if got := Covers([]string{c.san}, c.host); got != c.want {
			t.Errorf("Covers(%q, %q) = %v, want %v", c.san, c.host, got, c.want)
		}
	}
}

func TestSelectLibraryCertTieIsDeterministic(t *testing.T) {
	end := time.Now().AddDate(1, 0, 0)
	a := LibraryCert{ID: "a", SANs: []string{"*.example.com"}, NotAfter: end}
	b := LibraryCert{ID: "b", SANs: []string{"*.example.com"}, NotAfter: end}
	for _, lib := range [][]LibraryCert{{a, b}, {b, a}} {
		if c, ok := SelectLibraryCert("x.example.com", false, lib); !ok || c.ID != "a" {
			t.Fatalf("tie must go to the lowest id, got %q", c.ID)
		}
	}
}

func libraryRoutesOptions(backend string, hosts ...string) RoutesOptions {
	o := RoutesOptions{ServerName: "ingress", ListenAddr: ":443", TLS: true, ACMEEnabled: true, ACMEEmail: "ops@example.com",
		Hardening: &Hardening{TLSMinVersion: "1.2"}}
	for _, h := range hosts {
		o.Routes = append(o.Routes, ProxyRoute{Hosts: []string{h}, BackendDial: backend})
	}
	return o
}

func buildJSON(t *testing.T, o RoutesOptions) string {
	t.Helper()
	cfg, err := BuildRoutesConfig(o)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestEmptyTLSLibraryLeavesConfigByteIdentical(t *testing.T) {
	base := libraryRoutesOptions("127.0.0.1:9001", "a.example.com", "example.com")
	want := buildJSON(t, base)
	empty := base
	empty.TLSLibrary, empty.TLSLibrarySkipACME, empty.TLSLibraryOCSPStapling = []LibraryCert{}, true, false
	if got := buildJSON(t, empty); got != want {
		t.Fatalf("an empty library changed the config:\n%s\n%s", want, got)
	}
}

// Ingress runs once on the control plane; a replica on another node is only a
// different dial address, so certificate selection must not depend on it.
func TestTLSLibraryServesRemoteBackendAndLeavesApexAutomatic(t *testing.T) {
	ca := newTestCA(t)
	cert, key := ca.leaf(t, []string{"*.example.com"}, time.Now().Add(-time.Hour), time.Now().AddDate(1, 0, 0))
	o := libraryRoutesOptions("10.0.0.7:32768", "a.example.com", "example.com", "a.b.example.com")
	o.TLSLibrary = []LibraryCert{{ID: "c1", SANs: []string{"*.example.com"}, NotAfter: time.Now().AddDate(1, 0, 0), CertPEM: cert, KeyPEM: key}}
	o.TLSLibrarySkipACME = true
	cfg, err := BuildRoutesConfig(o)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Apps.HTTP.Servers["ingress"].AutomaticHTTPS.SkipCerts; strings.Join(got, ",") != "a.example.com" {
		t.Fatalf("skip_certificates = %v", got)
	}
	var automated []string
	for _, p := range cfg.Apps.TLS.Automation.Policies {
		automated = append(automated, p.Subjects...)
	}
	for _, h := range []string{"example.com", "a.b.example.com"} {
		if !slices.Contains(automated, h) {
			t.Fatalf("%s lost automatic issuance: %v", h, automated)
		}
	}
}
