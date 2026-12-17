package alerting

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type renewalStore map[string][]byte

func (s renewalStore) ListCertStorageKeys(_ context.Context, prefix string, _ bool) ([]string, error) {
	var out []string
	for k := range s {
		if strings.HasPrefix(k, prefix+"/") {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out, nil
}

func (s renewalStore) GetCertStorageValue(_ context.Context, key string) (*store.CertStorageValue, error) {
	v, ok := s[key]
	if !ok {
		return nil, store.ErrCertStorageKeyNotFound
	}
	return &store.CertStorageValue{Value: v}, nil
}

func (s renewalStore) SaveCertStorageValue(_ context.Context, key string, value []byte) error {
	s[key] = value
	return nil
}

func renewalPEM(t *testing.T, serial int64) []byte {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(serial), DNSNames: []string{"a.example.com"},
		Subject: pkix.Name{CommonName: "a.example.com"}, NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour)}
	ca := &x509.Certificate{Subject: pkix.Name{CommonName: "Test CA"}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	kb, err := x509.MarshalECPrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	// The key is stored beside the chain to prove it is filtered out.
	return append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb})...)
}

func TestCertRenewedEmitsOnceWithoutKey(t *testing.T) {
	ctx := context.Background()
	key := "certificates/acme/a.example.com/a.example.com.crt"
	st := renewalStore{key: renewalPEM(t, 1)}
	w := &CertRenewalWatcher{Store: st}
	scan := func() []CertRenewedEvent {
		t.Helper()
		out, err := w.Scan(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := scan(); len(got) != 0 {
		t.Fatalf("first sighting emitted %d events", len(got))
	}
	st[key] = renewalPEM(t, 2)
	got := scan()
	if len(got) != 1 {
		t.Fatalf("renewal emitted %d events, want 1", len(got))
	}
	e := got[0]
	if e.Host != "a.example.com" || e.Source != CertRenewedAutomatic || e.OldFingerprint == "" || e.OldFingerprint == e.Fingerprint {
		t.Fatalf("event = %+v", e)
	}
	if !strings.Contains(e.ChainPEM, "BEGIN CERTIFICATE") || strings.Contains(e.ChainPEM, "PRIVATE KEY") {
		t.Fatal("chain must hold certificates only")
	}
	if again := scan(); len(again) != 0 {
		t.Fatalf("unchanged certificate emitted %d events", len(again))
	}
}
