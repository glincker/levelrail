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

// flakyLibraryStore is a library listing that can be made to fail.
type flakyLibraryStore struct {
	*fakeStore
	lib []store.TLSLibraryCert
	err error
}

func (s *flakyLibraryStore) ListTLSLibraryCerts(context.Context) ([]store.TLSLibraryCert, error) {
	return s.lib, s.err
}

func TestController_TLSLibrary_TransientErrorKeepsTheLastGoodCertificate(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "certs.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ref := store.TLSLibrarySecretsKey("c1", 1, "s")
	resolver := &fakePEMResolver{values: map[string]string{
		ref + "/" + store.DomainTLSCertCertificateEnvKey: "chain-pem",
		ref + "/" + store.DomainTLSCertPrivateKeyEnvKey:  "key-pem",
	}}
	row := store.TLSLibraryCert{ID: "c1", ActiveVersion: 1, Status: store.TLSLibraryStatusActive, Active: store.TLSLibraryVersion{
		Version: 1, SANs: []string{"*.example.com"}, NotAfter: time.Now().AddDate(0, 6, 0), SecretRef: ref,
	}}
	svc := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"web.example.com"}}
	st := &flakyLibraryStore{fakeStore: &fakeStore{services: []store.DesiredService{svc}}, lib: []store.TLSLibraryCert{row}}
	rt := newFakeRuntime()
	rt.seedRunning(application.ContainerName("web", "img:v1", ""), 34567)
	// Boot builds a controller per pass and shares one PassMemory.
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
	st.lib = []store.TLSLibraryCert{row}
	served := pass()
	if served == automatic {
		t.Fatal("setup: the library certificate is not served")
	}

	resolver.err = errors.New("vault down")
	if got := pass(); got != served {
		t.Fatalf("a secrets error changed the config:\n%s\n%s", served, got)
	}
	resolver.err, st.err = nil, errors.New("database is locked")
	if got := pass(); got != served {
		t.Fatalf("a list error changed the config:\n%s\n%s", served, got)
	}

	st.lib, st.err = nil, nil
	if got := pass(); got != automatic {
		t.Fatalf("a removed certificate must fall back:\n%s", got)
	}
	st.err = errors.New("database is locked")
	if got := pass(); got != automatic {
		t.Fatalf("a removed certificate came back:\n%s", got)
	}
}
