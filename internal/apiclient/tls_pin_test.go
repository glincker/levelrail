package apiclient

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/tlspin"
)

func TestTLSFingerprintPin(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	sum := sha256.Sum256(srv.Certificate().Raw)
	good := hex.EncodeToString(sum[:])

	t.Setenv(EnvTLSFingerprint, good)
	if _, err := NewClient(srv.URL, "tok").ListApps(context.Background()); err != nil {
		t.Fatalf("pinned certificate refused: %v", err)
	}
	t.Setenv(EnvTLSFingerprint, strings.Repeat("0", 64))
	_, err := NewClient(srv.URL, "tok").ListApps(context.Background())
	var untrusted *tlspin.UntrustedError
	if !errors.As(err, &untrusted) {
		t.Fatalf("wrong fingerprint: err = %v, want UntrustedError", err)
	}
	if strings.Contains(err.Error(), good) {
		t.Fatalf("the refusal prints the new fingerprint to paste back: %v", err)
	}
}

func TestFetchInstanceInfoHonorsEnvPin(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	t.Setenv(EnvTLSFingerprint, strings.Repeat("0", 64))
	_, err := FetchInstanceInfo(context.Background(), nil, srv.URL)
	var untrusted *tlspin.UntrustedError
	if !errors.As(err, &untrusted) || hits.Load() != 0 {
		t.Fatalf("err = %v, hits = %d, want UntrustedError and no request", err, hits.Load())
	}
}

// Reconnecting with a new fingerprint reads the profile again during sign-in, which still holds the old one.
func TestConfirmedPinIsKeptOverTheSavedOne(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`[]`)) }))
	defer srv.Close()
	old := Credentials{APIURL: srv.URL, Token: "tok", TLSFingerprint: strings.Repeat("0", 64)}
	if err := WriteCredentialsFile("tlstest", "default", old, func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(srv.Certificate().Raw)
	RegisterTLSPin(srv.URL, hex.EncodeToString(sum[:]))
	if _, err := ReadCredentialsFile("tlstest", "default"); err != nil {
		t.Fatal(err)
	}
	if _, err := NewClient(srv.URL, "tok").ListApps(context.Background()); err != nil {
		t.Fatalf("the saved pin replaced the confirmed one: %v", err)
	}
}

type testCA struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

func newTestCA(t *testing.T) testCA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Test Local Authority"}, NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return testCA{cert, key}
}

func (ca testCA) leaf(t *testing.T, serial int64) *tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(serial), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.cert, &key.PublicKey, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func TestInternalRootPinOutlivesARenewal(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ca, other := newTestCA(t), newTestCA(t)
	var served atomic.Pointer[tls.Certificate]
	served.Store(ca.leaf(t, 2))
	var offered atomic.Pointer[x509.Certificate]
	offered.Store(ca.cert)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/tls/internal-ca") {
			_ = json.NewEncoder(w).Encode(InternalCA{PEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: offered.Load().Raw}))})
			return
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	srv.TLS = &tls.Config{GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
		return &tls.Config{Certificates: []tls.Certificate{*served.Load()}, MinVersion: tls.VersionTLS12}, nil
	}}
	// Fresh handshakes only, so each request meets the certificate served now.
	srv.Config.SetKeepAlivesEnabled(false)
	srv.StartTLS()
	defer srv.Close()
	ctx := context.Background()

	cert, err := ProbeCertificate(ctx, srv.URL, "")
	if err != nil || cert.PublicTrusted {
		t.Fatalf("probe = %+v, %v", cert, err)
	}
	creds := Credentials{APIURL: srv.URL, Token: "tok", TLSFingerprint: cert.Fingerprint}
	RegisterTLSPin(srv.URL, cert.Fingerprint)

	offered.Store(other.cert)
	if got, err := PinInternalRoot(ctx, creds); err == nil || got.TLSRoot != "" || got.TLSFingerprint == "" {
		t.Fatalf("a root that signed nothing here was pinned: %+v, %v", got, err)
	}
	offered.Store(ca.cert)
	creds, err = PinInternalRoot(ctx, creds)
	if err != nil || creds.TLSRoot == "" || creds.TLSFingerprint != "" {
		t.Fatalf("pin root = %+v, %v", creds, err)
	}
	if err := WriteCredentialsFile("tlstest", "default", creds, func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if saved, err := ReadCredentialsFile("tlstest", "default"); err != nil || saved.TLSRoot != creds.TLSRoot {
		t.Fatalf("saved = %+v, %v", saved, err)
	}

	served.Store(ca.leaf(t, 3))
	if _, err := NewClient(srv.URL, "tok").ListApps(ctx); err != nil {
		t.Fatalf("a renewed certificate was refused: %v", err)
	}
	served.Store(other.leaf(t, 4))
	if _, err := NewClient(srv.URL, "tok").ListApps(ctx); err == nil {
		t.Fatal("a certificate of another authority was accepted")
	}
}
