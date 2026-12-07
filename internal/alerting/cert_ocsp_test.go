package alerting

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"testing"
	"time"

	"golang.org/x/crypto/ocsp"

	"github.com/glincker/levelrail/internal/store"
)

type ocspFakeSource map[string]*store.CertStorageValue

func (f ocspFakeSource) ListCertStorageKeys(_ context.Context, _ string, _ bool) ([]string, error) {
	keys := make([]string, 0, len(f))
	for k := range f {
		keys = append(keys, k)
	}
	return keys, nil
}

func (f ocspFakeSource) GetCertStorageValue(_ context.Context, key string) (*store.CertStorageValue, error) {
	if v, ok := f[key]; ok {
		return v, nil
	}
	return nil, store.ErrCertStorageKeyNotFound
}

func ocspStaple(t *testing.T, status int, thisUpdate, nextUpdate time.Time) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "ca"},
		NotBefore: thisUpdate.Add(-time.Hour), NotAfter: nextUpdate.Add(time.Hour), IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	ca, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := ocsp.CreateResponse(ca, ca, ocsp.Response{Status: status, SerialNumber: big.NewInt(7),
		ThisUpdate: thisUpdate, NextUpdate: nextUpdate, RevokedAt: thisUpdate, RevocationReason: ocsp.Unspecified}, key)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestListOCSPStatuses(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	src := ocspFakeSource{
		"ocsp/good.example.com-aa":    {Value: ocspStaple(t, ocsp.Good, now.Add(-time.Hour), now.Add(24*time.Hour)), ModifiedAt: now},
		"ocsp/revoked.example.com-bb": {Value: ocspStaple(t, ocsp.Revoked, now.Add(-time.Hour), now.Add(24*time.Hour)), ModifiedAt: now},
		"ocsp/stale.example.com-cc":   {Value: ocspStaple(t, ocsp.Good, now.Add(-48*time.Hour), now.Add(-time.Hour)), ModifiedAt: now},
		"ocsp/junk.example.com-dd":    {Value: []byte("junk"), ModifiedAt: now},
	}
	infos := []CertInfo{
		{Domain: "good.example.com"}, {Domain: "revoked.example.com"}, {Domain: "stale.example.com"}, {Domain: "junk.example.com"},
		{Domain: "missing.example.com", HasOCSPResponder: true}, {Domain: "le.example.com"},
	}
	got := ListOCSPStatuses(context.Background(), src, infos, now, nil)
	want := map[string]string{
		"good.example.com": OCSPGood, "revoked.example.com": OCSPRevoked, "stale.example.com": OCSPStale,
		"junk.example.com": OCSPUnknown, "missing.example.com": OCSPNoStaple, "le.example.com": OCSPNoResponder,
	}
	for d, w := range want {
		if got[d].Status != w {
			t.Errorf("%s: status %q, want %q", d, got[d].Status, w)
		}
	}
	if !got["revoked.example.com"].NeedsAttention() || !got["stale.example.com"].NeedsAttention() || got["le.example.com"].NeedsAttention() {
		t.Error("NeedsAttention mismatch")
	}
}

func TestOCSPKeyMatchIsExact(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	src := ocspFakeSource{
		"ocsp/a.com-b.net-ee": {Value: ocspStaple(t, ocsp.Revoked, now.Add(-time.Hour), now.Add(24*time.Hour)), ModifiedAt: now},
	}
	got := ListOCSPStatuses(context.Background(), src, []CertInfo{{Domain: "a.com", HasOCSPResponder: true}}, now, nil)
	if got["a.com"].Status != OCSPNoStaple {
		t.Fatalf("a.com matched another domain's staple: %q", got["a.com"].Status)
	}
}
