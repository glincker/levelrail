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

type testCA struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	pem  string
}

func newTestCA(t *testing.T) testCA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Test Root"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(5, 0, 0),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := x509.ParseCertificate(der)
	return testCA{cert: c, key: key, pem: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))}
}

// leaf issues a server certificate; returns cert PEM and key PEM.
func (ca testCA) leaf(t *testing.T, names []string, notBefore, notAfter time.Time) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: names[0]},
		DNSNames: names, NotBefore: notBefore, NotAfter: notAfter, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.cert, &key.PublicKey, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	kd, _ := x509.MarshalPKCS8PrivateKey(key)
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kd}))
}

func TestValidateLibraryCert(t *testing.T) {
	ca := newTestCA(t)
	now := time.Now()
	good, goodKey := ca.leaf(t, []string{"*.example.com", "example.com"}, now.Add(-time.Hour), now.AddDate(0, 6, 0))
	_, otherKey := ca.leaf(t, []string{"x.example.com"}, now.Add(-time.Hour), now.AddDate(0, 6, 0))
	expired, expiredKey := ca.leaf(t, []string{"old.example.com"}, now.AddDate(-1, 0, 0), now.AddDate(0, 0, -1))
	pool := x509.NewCertPool()
	pool.AddCert(ca.cert)

	t.Run("good pair trusted by extra roots", func(t *testing.T) {
		v := ValidateLibraryCert(good+ca.pem, goodKey, now, 30, 10, pool)
		if !v.OK() || !v.Report.KeyMatches || !v.Report.Trusted || v.Report.ChainReordered || v.Report.ChainLength != 2 {
			t.Fatalf("report = %+v", v.Report)
		}
		if strings.Join(v.Report.SANs, ",") != "*.example.com,example.com" || len(v.Report.Fingerprint) != 64 {
			t.Fatalf("names or fingerprint wrong: %+v", v.Report)
		}
	})
	t.Run("untrusted is a warning only", func(t *testing.T) {
		v := ValidateLibraryCert(good, goodKey, now, 30, 10, nil)
		if !v.OK() || v.Report.Trusted || v.Report.TrustProblem == "" {
			t.Fatalf("report = %+v", v.Report)
		}
	})
	t.Run("wrong key", func(t *testing.T) {
		v := ValidateLibraryCert(good, otherKey, now, 30, 10, pool)
		if v.OK() || v.Report.KeyMatches {
			t.Fatalf("mismatched key accepted: %+v", v.Report)
		}
		for _, e := range v.Report.Errors {
			if strings.Contains(e, "PRIVATE KEY") || strings.Contains(e, otherKey[30:60]) {
				t.Fatalf("error echoes key material: %q", e)
			}
		}
	})
	t.Run("expired", func(t *testing.T) {
		v := ValidateLibraryCert(expired, expiredKey, now, 30, 10, pool)
		if v.OK() || !v.Report.Expired {
			t.Fatalf("expired accepted: %+v", v.Report)
		}
	})
	t.Run("misordered chain is repaired", func(t *testing.T) {
		v := ValidateLibraryCert(ca.pem+good, goodKey, now, 30, 10, pool)
		if !v.OK() || !v.Report.ChainReordered {
			t.Fatalf("report = %+v", v.Report)
		}
		first := parseCertBlocks(v.ChainPEM)[0]
		if first.IsCA || first.Subject.CommonName != "*.example.com" {
			t.Fatalf("repaired chain does not start with the leaf: %s", first.Subject.CommonName)
		}
	})
	t.Run("CA certificate as leaf is refused", func(t *testing.T) {
		caKey, _ := x509.MarshalPKCS8PrivateKey(ca.key)
		v := ValidateLibraryCert(ca.pem, string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: caKey})), now, 30, 10, pool)
		if v.OK() || !strings.Contains(strings.Join(v.Report.Errors, ";"), "CA certificate") {
			t.Fatalf("CA leaf accepted: %+v", v.Report.Errors)
		}
	})
	t.Run("chain longer than the limit is refused", func(t *testing.T) {
		v := ValidateLibraryCert(good+ca.pem+ca.pem, goodKey, now, 30, 2, pool)
		if v.OK() || v.Report.ChainLength != 3 {
			t.Fatalf("long chain accepted: %+v", v.Report)
		}
	})
	t.Run("expires soon warns", func(t *testing.T) {
		soon, soonKey := ca.leaf(t, []string{"soon.example.com"}, now.Add(-time.Hour), now.AddDate(0, 0, 10))
		v := ValidateLibraryCert(soon, soonKey, now, 30, 10, pool)
		if !v.OK() || !v.Report.ExpiresSoon {
			t.Fatalf("report = %+v", v.Report)
		}
	})
}

func TestCoversWildcardOneLabelNotApex(t *testing.T) {
	cases := []struct {
		san, host string
		want      bool
	}{
		{"*.example.com", "a.example.com", true},
		{"*.example.com", "A.Example.com", true},
		{"*.example.com", "example.com", false},
		{"*.example.com", "a.b.example.com", false},
		{"*.example.com", "*.example.com", true},
		{"example.com", "example.com", true},
		{"example.com", "a.example.com", false},
		{"*.example.com", "aexample.com", false},
	}
	for _, c := range cases {
		if got := Covers([]string{c.san}, c.host); got != c.want {
			t.Errorf("Covers(%q, %q) = %v, want %v", c.san, c.host, got, c.want)
		}
	}
}

func TestSelectLibraryCertPrecedence(t *testing.T) {
	now := time.Now()
	wild := LibraryCert{ID: "w", SANs: []string{"*.example.com"}, NotAfter: now.AddDate(1, 0, 0)}
	exact := LibraryCert{ID: "e", SANs: []string{"app.example.com"}, NotAfter: now.AddDate(0, 1, 0)}
	later := LibraryCert{ID: "w2", SANs: []string{"*.example.com"}, NotAfter: now.AddDate(2, 0, 0)}
	lib := []LibraryCert{wild, exact, later}

	if _, ok := SelectLibraryCert("app.example.com", true, lib); ok {
		t.Fatal("per-app upload must win over the library")
	}
	if c, _ := SelectLibraryCert("app.example.com", false, lib); c.ID != "e" {
		t.Fatalf("exact SAN must beat wildcard, got %s", c.ID)
	}
	if c, _ := SelectLibraryCert("other.example.com", false, lib); c.ID != "w2" {
		t.Fatalf("latest expiry wins among wildcards, got %s", c.ID)
	}
	if _, ok := SelectLibraryCert("example.com", false, lib); ok {
		t.Fatal("wildcard must not cover the apex")
	}
	imp := ImpactOf(LibraryCert{ID: "new", SANs: []string{"*.example.com"}, NotAfter: now.AddDate(3, 0, 0)},
		[]string{"app.example.com", "b.example.com", "own.example.com", "example.com"}, map[string]bool{"own.example.com": true}, []LibraryCert{exact})
	if strings.Join(imp.NewlyCovered, ",") != "b.example.com" || strings.Join(imp.Shadowed, ",") != "own.example.com" || len(imp.Conflicts) != 0 {
		t.Fatalf("impact = %+v", imp)
	}
}

func TestTLSLibraryConfigGolden(t *testing.T) {
	ca := newTestCA(t)
	now := time.Now()
	appCert, appKey := ca.leaf(t, []string{"*.example.com"}, now.Add(-time.Hour), now.AddDate(0, 6, 0))
	libCert, libKey := ca.leaf(t, []string{"*.example.com"}, now.Add(-time.Hour), now.AddDate(1, 0, 0))
	lib := LibraryCert{ID: "c1", SANs: []string{"*.example.com"}, NotAfter: now.AddDate(1, 0, 0), CertPEM: libCert, KeyPEM: libKey}
	cfg, err := BuildRoutesConfig(RoutesOptions{
		ServerName: "ingress", ListenAddr: ":443", TLS: true, ACMEEnabled: true, ACMEEmail: "ops@example.com",
		Hardening: &Hardening{TLSMinVersion: "1.2"},
		Routes: []ProxyRoute{
			{Hosts: []string{"a.example.com"}, BackendDial: "127.0.0.1:9001"},
			{Hosts: []string{"b.example.com"}, BackendDial: "127.0.0.1:9002"},
			{Hosts: []string{"other.test"}, BackendDial: "127.0.0.1:9003"},
		},
		TLSCertificates:    []TLSCertificateOverride{{Host: "a.example.com", CertPEM: appCert, KeyPEM: appKey}},
		TLSLibrary:         []LibraryCert{lib},
		TLSLibrarySkipACME: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	pairs := cfg.Apps.TLS.Certificates["load_pem"].([]CertKeyPEMPair)
	if len(pairs) != 2 || pairs[0].Tags[0] != "a.example.com" || pairs[1].Tags[0] != lib.Tag() {
		t.Fatalf("load_pem = %+v", pairs)
	}
	if !cfg.Apps.TLS.DisableOCSPStapling {
		t.Fatal("stapling must be off for loaded certificates when the switch is off")
	}
	server := cfg.Apps.HTTP.Servers["ingress"]
	pol := server.TLSConnectionPolicies
	// Both wildcard certificates cover both hosts, so each host is pinned, then the catch-all.
	if len(pol) != 3 || pol[2].Match != nil || pol[2].ProtocolMin != "tls1.2" {
		t.Fatalf("policies = %+v", pol)
	}
	want := map[string]string{"a.example.com": "a.example.com", "b.example.com": lib.Tag()}
	for _, p := range pol[:2] {
		if p.Match == nil || len(p.Match.SNI) != 1 || p.CertSelection == nil || want[p.Match.SNI[0]] != p.CertSelection.AnyTag[0] || p.ProtocolMin != "tls1.2" {
			t.Fatalf("pinned policy = %+v", p)
		}
	}
	if server.AutomaticHTTPS == nil || strings.Join(server.AutomaticHTTPS.SkipCerts, ",") != "b.example.com" {
		t.Fatalf("skip_certificates = %+v", server.AutomaticHTTPS)
	}
	for _, p := range cfg.Apps.TLS.Automation.Policies {
		for _, s := range p.Subjects {
			if s == "b.example.com" {
				t.Fatalf("covered host still has an automation subject: %+v", p)
			}
		}
	}
	served := cfg.LibraryServed()
	if len(served) != 1 || served[0].Host != "b.example.com" || served[0].CertPEM != libCert {
		t.Fatalf("served = %+v", served)
	}
}

func TestTLSLibraryPinsEveryLibraryHost(t *testing.T) {
	lib := LibraryCert{ID: "c1", SANs: []string{"*.example.com"}, NotAfter: time.Now().AddDate(1, 0, 0)}
	plan := planTLSLibrary([]string{"solo.example.com", "other.test"}, nil, []LibraryCert{lib})
	if plan.pinned["solo.example.com"] != lib.Tag() || len(plan.pinned) != 1 {
		t.Fatalf("a host only one library certificate covers must still be pinned: %+v", plan.pinned)
	}
	pol := sniPolicies(plan.pinned, TLSConnectionPolicy{ProtocolMin: "tls1.3"})
	if len(pol) != 1 || pol[0].ProtocolMin != "tls1.3" || pol[0].CertSelection.AnyTag[0] != lib.Tag() {
		t.Fatalf("policies = %+v", pol)
	}
}
