package ingress

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"log/slog"
	"math/big"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

// libraryFakeStore adds the optional library listing to the shared fake store.
type libraryFakeStore struct {
	*fakeStore
	lib []store.TLSLibraryCert
}

func (s *libraryFakeStore) ListTLSLibraryCerts(context.Context) ([]store.TLSLibraryCert, error) {
	return s.lib, nil
}

func TestController_TLSLibrary_LoadsCoveredHostSkipsACMEAndPublishes(t *testing.T) {
	ctx := context.Background()
	desired := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"web.example.com"}}
	rt := newFakeRuntime()
	rt.seedRunning(application.ContainerName(desired.Name, desired.Image, ""), 34567)

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	notAfter := time.Now().Add(90 * 24 * time.Hour).UTC().Truncate(time.Second)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(7), DNSNames: []string{"*.example.com"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: notAfter}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	chain := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))

	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "certs.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	svc := store.TLSLibrarySecretsKey("c1", 2, "abc")
	resolver := &fakePEMResolver{values: map[string]string{
		svc + "/" + store.DomainTLSCertCertificateEnvKey: chain,
		svc + "/" + store.DomainTLSCertPrivateKeyEnvKey:  "key-pem",
	}}
	st := &libraryFakeStore{fakeStore: &fakeStore{services: []store.DesiredService{desired}}, lib: []store.TLSLibraryCert{{
		ID: "c1", Name: "corp", ActiveVersion: 2, Status: store.TLSLibraryStatusActive,
		Active: store.TLSLibraryVersion{Version: 2, SANs: []string{"*.example.com"}, NotAfter: notAfter, SecretRef: svc},
	}}}
	applier := &fakeApplier{}
	c := New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler)), WithDomainTLSCertSecrets(resolver), WithCertStore(db))
	if _, err := c.Reconcile(ctx); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	cfg := applier.lastCfg
	pairs, _ := cfg.Apps.TLS.Certificates["load_pem"].([]ingress.CertKeyPEMPair)
	if len(pairs) != 1 || pairs[0].KeyPEM != "key-pem" || pairs[0].Tags[0] != "levelrail-library-c1" {
		t.Fatalf("load_pem = %+v", pairs)
	}
	srv := cfg.Apps.HTTP.Servers["ingress"]
	if srv == nil {
		for _, s := range cfg.Apps.HTTP.Servers {
			if s.AutomaticHTTPS != nil && len(s.AutomaticHTTPS.SkipCerts) > 0 {
				srv = s
			}
		}
	}
	if srv == nil || srv.AutomaticHTTPS == nil || !slices.Contains(srv.AutomaticHTTPS.SkipCerts, "web.example.com") {
		t.Fatalf("covered host is not skipped for automatic issuance")
	}
	got, err := alerting.ListCertificates(ctx, db, 0, time.Now(), nil)
	if err != nil || len(got) != 1 || !got[0].Custom || got[0].Domain != "web.example.com" || !got[0].NotAfter.Equal(notAfter) {
		t.Fatalf("published = %+v, %v", got, err)
	}

	// A second pass keeps the published chain instead of pruning and rewriting it.
	if _, err := c.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := alerting.ListCertificates(ctx, db, 0, time.Now(), nil); len(got) != 1 {
		t.Fatalf("second pass published = %+v", got)
	}
}
