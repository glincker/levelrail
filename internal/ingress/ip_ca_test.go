package ingress

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestIPRootCANameConstraints(t *testing.T) {
	now := time.Now()
	_, certPEM, keyPEM, err := NewIPRootCA([]string{"203.0.113.7", "192.168.1.5"}, now)
	if err != nil {
		t.Fatal(err)
	}
	cb, _ := pem.Decode(certPEM)
	root, err := x509.ParseCertificate(cb.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	kb, _ := pem.Decode(keyPEM)
	key, err := x509.ParseECPrivateKey(kb.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(root)
	verify := func(dns []string, ips []net.IP) error {
		leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
			SerialNumber: big.NewInt(2), DNSNames: dns, IPAddresses: ips,
			NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour),
			ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		}, root, &leafKey.PublicKey, key)
		if err != nil {
			t.Fatal(err)
		}
		leaf, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		_, err = leaf.Verify(x509.VerifyOptions{Roots: pool})
		return err
	}
	if err := verify(nil, []net.IP{net.ParseIP("192.168.1.5")}); err != nil {
		t.Fatalf("served address must verify: %v", err)
	}
	for name, err := range map[string]error{
		"dns name":              verify([]string{"levelrail.dev"}, nil),
		"dns name beside an ip": verify([]string{"levelrail.dev"}, []net.IP{net.ParseIP("192.168.1.5")}),
		"other address":         verify(nil, []net.IP{net.ParseIP("192.168.1.6")}),
		"ipv6 address":          verify(nil, []net.IP{net.ParseIP("2001:db8::1")}),
	} {
		var invalid x509.CertificateInvalidError
		if !errors.As(err, &invalid) || invalid.Reason != x509.CANotAuthorizedForThisName {
			t.Errorf("%s: err = %v, want a name constraint failure", name, err)
		}
	}
}

func TestEnsureIPCAAndExport(t *testing.T) {
	ctx, now := t.Context(), time.Now()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	first, err := EnsureIPCA(ctx, db, []string{"192.168.1.5", "10.0.0.5"}, now)
	if err != nil || !IsIPCAKey(first) {
		t.Fatalf("ensure = %q %v", first, err)
	}
	if again, err := EnsureIPCA(ctx, db, []string{"10.0.0.5", "192.168.1.5"}, now); err != nil || again != first {
		t.Fatalf("same addresses = %q %v, want %q", again, err, first)
	}
	changed, err := EnsureIPCA(ctx, db, []string{"10.0.0.6"}, now)
	if err != nil || changed == first {
		t.Fatalf("changed addresses = %q %v", changed, err)
	}
	if _, err := LoadIPRootCA(ctx, db); !errors.Is(err, ErrNoInternalRoot) {
		t.Fatalf("export without state = %v", err)
	}
	if err := SaveIPHostingState(ctx, db, &IPHostingState{Mode: "lan", CAID: "local"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveCertStorageValue(ctx, ipCAStorageKey("local", "root.crt"), []byte("x")); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadIPRootCA(ctx, db); !errors.Is(err, ErrNoInternalRoot) {
		t.Fatalf("the shared authority must never be exported: %v", err)
	}
	if err := SaveIPHostingState(ctx, db, &IPHostingState{Mode: "lan", CAID: changed}); err != nil {
		t.Fatal(err)
	}
	root, err := LoadIPRootCA(ctx, db)
	if err != nil || len(root.Certificate.PermittedIPRanges) != 1 || root.Certificate.PermittedIPRanges[0].IP.String() != "10.0.0.6" {
		t.Fatalf("export = %+v %v", root, err)
	}
	if err := SaveIPHostingState(ctx, db, nil); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := LoadIPHostingState(ctx, db); ok || err != nil {
		t.Fatalf("state not removed: %v %v", ok, err)
	}
}
