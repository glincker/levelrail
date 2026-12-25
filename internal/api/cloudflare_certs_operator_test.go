package api

import (
	"context"
	"crypto/x509"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type readableCertSecrets struct{ *fakeDomainTLSCertSecrets }

func (r readableCertSecrets) Resolve(_ context.Context, svc, key string) (string, error) {
	return r.values[svc+"/"+key], nil
}

func TestOperatorCertTrustedByEdgeForUpload(t *testing.T) {
	const host = "app.example.com"
	secrets := readableCertSecrets{newFakeDomainTLSCertSecrets()}
	rt, db := newTestRouterWithDomainTLSCertSecrets(t, secrets)
	seedAppWithDomain(t, db)
	ctx := context.Background()
	chain, _ := selfSignedPEMFor(t, host, time.Now().Add(-time.Hour))
	secrets.values[store.DomainTLSCertSecretsKey(host)+"/"+store.DomainTLSCertCertificateEnvKey] = chain
	if err := db.SetDomainTLSCert(ctx, host, time.Now(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { originTrustRoots = nil })

	for _, trusted := range []bool{false, true} {
		originTrustRoots = x509.NewCertPool()
		if trusted {
			originTrustRoots.AppendCertsFromPEM([]byte(chain))
		}
		got, err := rt.operatorCertTrustedByEdge(ctx, host, time.Now())
		if err != nil || got != trusted {
			t.Errorf("trusted root %v: got %v, %v", trusted, got, err)
		}
	}
}
