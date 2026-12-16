package ingress

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

// A replaced key may be compromised, so an unreadable new version must not
// keep the old version served.
func TestController_TLSLibrary_UnreadableNewVersionDoesNotServeTheOldOne(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "certs.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ref1 := store.TLSLibrarySecretsKey("c1", 1, "s")
	resolver := &fakePEMResolver{values: map[string]string{
		ref1 + "/" + store.DomainTLSCertCertificateEnvKey: "chain-pem-v1",
		ref1 + "/" + store.DomainTLSCertPrivateKeyEnvKey:  "key-pem-v1",
	}}
	v1 := store.TLSLibraryCert{ID: "c1", ActiveVersion: 1, Status: store.TLSLibraryStatusActive, Active: store.TLSLibraryVersion{
		Version: 1, SANs: []string{"*.example.com"}, NotAfter: time.Now().AddDate(0, 6, 0), SecretRef: ref1,
	}}
	svc := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"web.example.com"}}
	st := &flakyLibraryStore{fakeStore: &fakeStore{services: []store.DesiredService{svc}}, lib: []store.TLSLibraryCert{v1}}
	rt := newFakeRuntime()
	rt.seedRunning(application.ContainerName("web", "img:v1", ""), 34567)
	memory := NewPassMemory()
	pass := func() string {
		t.Helper()
		applier := &fakeApplier{}
		c := New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler)), WithDomainTLSCertSecrets(resolver), WithCertStore(db), WithPassMemory(memory))
		if _, err := c.Reconcile(ctx); err != nil {
			t.Fatalf("Reconcile() error = %v", err)
		}
		b, err := json.Marshal(applier.lastCfg.Apps.TLS)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	st.lib = nil
	automatic := pass()
	st.lib = []store.TLSLibraryCert{v1}
	if pass() == automatic {
		t.Fatal("setup: version 1 is not served")
	}

	v2 := v1
	v2.ActiveVersion = 2
	v2.Active.Version = 2
	v2.Active.SecretRef = store.TLSLibrarySecretsKey("c1", 2, "t")
	st.lib = []store.TLSLibraryCert{v2}
	resolver.err = errors.New("secret missing")
	if got := pass(); got != automatic {
		t.Fatalf("the old version is still served after a replace:\n%s", got)
	}
}
