package ingress

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestValidateLibraryCertInputs(t *testing.T) {
	ca := newTestCA(t)
	now := time.Now()
	cert, key := ca.leaf(t, []string{"a.example.com"}, now.Add(-time.Hour), now.AddDate(1, 0, 0))
	future, futureKey := ca.leaf(t, []string{"a.example.com"}, now.Add(time.Hour), now.AddDate(1, 0, 0))
	bad, badKey := ca.leaf(t, []string{"foo*.example.com"}, now.Add(-time.Hour), now.AddDate(1, 0, 0))
	pool := x509.NewCertPool()
	pool.AddCert(ca.cert)
	block, _ := pem.Decode([]byte(cert))
	trusted := pemString("TRUSTED CERTIFICATE", append(slices.Clone(block.Bytes), 0x30, 0x00))
	bom := string(rune(0xFEFF))

	for _, c := range []struct{ name, cert, key, want string }{
		{"byte order mark", bom + cert, bom + key, ""},
		{"trusted certificate block", trusted, key, ""},
		{"escaped newlines", strings.ReplaceAll(cert, "\n", `\n`), strings.ReplaceAll(key, "\n", `\n`), ""},
		{"indented", "  " + strings.ReplaceAll(cert, "\n", "\n  "), key, ""},
		{"DER certificate", "0�\x01\x0a0�", key, "openssl x509 -inform der"},
		{"PFX", "0�\x09\x01\x02\x01\x030�", key, "openssl pkcs12"},
		{"P7B", pemString("PKCS7", []byte("x")), key, "openssl pkcs7"},
		{"DER key", cert, "0�\x01\x02\x01\x00", "openssl pkey -inform der"},
		{"OpenSSH key", cert, pemString("OPENSSH PRIVATE KEY", []byte("x")), "ssh-keygen"},
		{"partial wildcard", bad, badKey, "is not usable"},
	} {
		t.Run(c.name, func(t *testing.T) {
			v := ValidateLibraryCert(c.cert, c.key, now, 30, 10, pool)
			errs := strings.Join(v.Report.Errors, ";")
			if c.want == "" && !v.OK() {
				t.Fatalf("refused: %s", errs)
			}
			if c.want != "" && (v.OK() || !strings.Contains(errs, c.want)) {
				t.Fatalf("errors = %q, want %q", errs, c.want)
			}
		})
	}

	t.Run("not yet valid is not also untrusted", func(t *testing.T) {
		v := ValidateLibraryCert(future, futureKey, now, 30, 10, pool)
		if v.OK() || !v.Report.Trusted || v.Report.TrustProblem != "" {
			t.Fatalf("report = %+v", v.Report)
		}
	})
}

func TestValidateLibraryCertExpiredIntermediateIsNamed(t *testing.T) {
	root := newTestCA(t)
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	tmpl := *root.cert
	tmpl.Subject.CommonName, tmpl.NotBefore, tmpl.NotAfter = "Old Intermediate", now.AddDate(-2, 0, 0), now.AddDate(0, 0, -1)
	tmpl.RawSubject, tmpl.SubjectKeyId = nil, nil
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, root.cert, &k.PublicKey, root.key)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	inter := testCA{cert: parsed, key: k, pem: pemString("CERTIFICATE", der)}
	cert, key := inter.leaf(t, []string{"a.example.com"}, now.Add(-time.Hour), now.AddDate(1, 0, 0))
	pool := x509.NewCertPool()
	pool.AddCert(root.cert)
	v := ValidateLibraryCert(cert+inter.pem, key, now, 30, 10, pool)
	if errs := strings.Join(v.Report.Errors, ";"); !strings.Contains(errs, `"Old Intermediate"`) {
		t.Fatalf("errors = %q", errs)
	}
}

func TestImpactOfReportsHostsAReplacementDrops(t *testing.T) {
	old := LibraryCert{ID: "c1", SANs: []string{"a.example.com", "b.example.com"}}
	next := LibraryCert{ID: "c1", SANs: []string{"other.test"}}
	spare := LibraryCert{ID: "c2", SANs: []string{"b.example.com"}}
	got := ImpactOf(next, []string{"a.example.com", "b.example.com"}, map[string]bool{}, []LibraryCert{old, spare})
	if !slices.Equal(got.NoLongerCovered, []string{"a.example.com"}) {
		t.Fatalf("no longer covered = %v", got.NoLongerCovered)
	}
}
