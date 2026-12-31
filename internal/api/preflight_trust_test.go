package api

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/preflight"
	"github.com/glincker/levelrail/kit/netguard"
)

// preflightCAServer serves TLS with a leaf signed by a throwaway CA and returns the CA's PEM.
func preflightCAServer(t *testing.T) (*httptest.Server, []byte) {
	t.Helper()
	newKey := func() *ecdsa.PrivateKey {
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	sign := func(tpl, parent *x509.Certificate, pub *ecdsa.PublicKey, key *ecdsa.PrivateKey) *x509.Certificate {
		der, err := x509.CreateCertificate(rand.Reader, tpl, parent, pub, key)
		if err != nil {
			t.Fatal(err)
		}
		c, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	caKey, leafKey := newKey(), newKey()
	now := time.Now()
	caTpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test root"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	ca := sign(caTpl, caTpl, &caKey.PublicKey, caKey)
	leaf := sign(&x509.Certificate{
		SerialNumber: big.NewInt(2), NotBefore: caTpl.NotBefore, NotAfter: caTpl.NotAfter,
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}, ca, &leafKey.PublicKey, caKey)

	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	srv.TLS = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{{Certificate: [][]byte{leaf.Raw}, PrivateKey: leafKey}}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv, netguard.EncodeCerts([]*x509.Certificate{ca})
}

func TestPreflightGitTrust(t *testing.T) {
	t.Setenv(gitprovider.AllowPrivateEnv, "true")
	t.Setenv(netguard.AllowPrivateEnv, "")
	srv, ca := preflightCAServer(t)
	git := (&Router{}).preflightEnv(context.Background(), preflight.Request{NodeID: "remote"}, nil, nil).Git

	if err := git.Check(context.Background(), srv.URL+"/repo.git", ""); err == nil {
		t.Fatal("check succeeded without the trust anchor")
	}
	if _, err := netguard.DefaultTrust.Set(ca); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = netguard.DefaultTrust.Set(nil) })
	// The empty 200 is not a git listing, so only a transport failure would mean TLS broke.
	if err := git.Check(context.Background(), srv.URL+"/repo.git", ""); err != nil && strings.Contains(err.Error(), "reach repository") {
		t.Fatalf("check with anchor: %v", err)
	}
}
