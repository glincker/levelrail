package ingress

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"log/slog"
	"math/big"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

type libraryHarness struct {
	t        *testing.T
	store    *libraryFakeStore
	resolver *fakePEMResolver
	certs    *store.DB
}

func newLibraryHarness(t *testing.T) *libraryHarness {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "certs.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	svc := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"web.example.com"}}
	return &libraryHarness{t: t, certs: db, resolver: &fakePEMResolver{values: map[string]string{}},
		store: &libraryFakeStore{fakeStore: &fakeStore{services: []store.DesiredService{svc}}}}
}

func (h *libraryHarness) row(id string, version int, notAfter time.Time) store.TLSLibraryCert {
	h.t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		h.t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(int64(version)), DNSNames: []string{"*.example.com"},
		NotBefore: time.Now().AddDate(-1, 0, 0), NotAfter: notAfter}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		h.t.Fatal(err)
	}
	ref := store.TLSLibrarySecretsKey(id, version, "s")
	h.resolver.values[ref+"/"+store.DomainTLSCertCertificateEnvKey] = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	h.resolver.values[ref+"/"+store.DomainTLSCertPrivateKeyEnvKey] = "key-" + ref
	return store.TLSLibraryCert{ID: id, Name: id, ActiveVersion: version, Status: store.TLSLibraryStatusActive,
		Active: store.TLSLibraryVersion{Version: version, SANs: []string{"*.example.com"}, NotAfter: notAfter, SecretRef: ref}}
}

func (h *libraryHarness) controller(opts ...Option) (*Controller, *fakeApplier) {
	rt := newFakeRuntime()
	rt.seedRunning(application.ContainerName("web", "img:v1", ""), 34567)
	applier := &fakeApplier{}
	all := append([]Option{WithLogger(slog.New(slog.DiscardHandler)), WithDomainTLSCertSecrets(h.resolver), WithCertStore(h.certs)}, opts...)
	return New(h.store, rt, applier, all...), applier
}

func (h *libraryHarness) pass(c *Controller, a *fakeApplier) (*ingress.Config, string) {
	h.t.Helper()
	if _, err := c.Reconcile(context.Background()); err != nil {
		h.t.Fatalf("Reconcile() error = %v", err)
	}
	b, err := json.Marshal(a.lastCfg)
	if err != nil {
		h.t.Fatal(err)
	}
	return a.lastCfg, string(b)
}

// assertAutomatic checks the host is issued automatically and no library TLS is left behind.
func assertAutomatic(t *testing.T, cfg *ingress.Config) {
	t.Helper()
	if pairs, ok := cfg.Apps.TLS.Certificates["load_pem"]; ok {
		t.Fatalf("load_pem = %+v, want none", pairs)
	}
	var subjects []string
	for _, p := range cfg.Apps.TLS.Automation.Policies {
		subjects = append(subjects, p.Subjects...)
	}
	if !slices.Contains(subjects, "web.example.com") {
		t.Fatalf("host has no automatic issuance: %v", subjects)
	}
	for _, s := range cfg.Apps.HTTP.Servers {
		if s.AutomaticHTTPS != nil && len(s.AutomaticHTTPS.SkipCerts) > 0 {
			t.Fatalf("host still skipped: %v", s.AutomaticHTTPS.SkipCerts)
		}
		for _, p := range s.TLSConnectionPolicies {
			if p.CertSelection != nil {
				t.Fatalf("host still pinned: %+v", p)
			}
		}
	}
}

func TestController_TLSLibrary_FallsBackToAutomaticIssuance(t *testing.T) {
	live := time.Now().AddDate(0, 6, 0)
	for name, breakIt := range map[string]func(h *libraryHarness) []Option{
		"expired": func(h *libraryHarness) []Option {
			h.store.lib = []store.TLSLibraryCert{h.row("c1", 1, time.Now().Add(-time.Minute))}
			return nil
		},
		"key cannot be resolved": func(h *libraryHarness) []Option {
			h.store.lib = []store.TLSLibraryCert{h.row("c1", 1, live)}
			h.resolver.err = errors.New("vault down")
			return nil
		},
		"library switched off": func(h *libraryHarness) []Option {
			h.store.lib = []store.TLSLibraryCert{h.row("c1", 1, live)}
			return []Option{WithTLSLibrarySettings(func(context.Context) TLSLibrarySettings { return TLSLibrarySettings{} })}
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newLibraryHarness(t)
			c, a := h.controller(breakIt(h)...)
			cfg, _ := h.pass(c, a)
			assertAutomatic(t, cfg)
		})
	}
}

func TestController_TLSLibrary_DeleteWhileInUseAndRollback(t *testing.T) {
	h := newLibraryHarness(t)
	v1 := h.row("c1", 1, time.Now().AddDate(0, 6, 0))
	v2 := h.row("c1", 2, time.Now().AddDate(1, 0, 0))
	c, a := h.controller()
	_, never := h.pass(c, a)

	for _, row := range []store.TLSLibraryCert{v2, v1} {
		h.store.lib = []store.TLSLibraryCert{row}
		cfg, _ := h.pass(c, a)
		pairs, _ := cfg.Apps.TLS.Certificates["load_pem"].([]ingress.CertKeyPEMPair)
		if len(pairs) != 1 || pairs[0].KeyPEM != "key-"+row.Active.SecretRef {
			t.Fatalf("version %d is not the one served: %d pairs", row.ActiveVersion, len(pairs))
		}
	}

	h.store.lib = nil
	cfg, after := h.pass(c, a)
	assertAutomatic(t, cfg)
	if after != never {
		t.Fatalf("removing the certificate did not restore the earlier config:\n%s\n%s", never, after)
	}
	if got, err := alerting.ListCertificates(context.Background(), h.certs, 0, time.Now(), nil); err != nil || len(got) != 0 {
		t.Fatalf("published chain left behind: %+v, %v", got, err)
	}
}

func TestController_TLSLibrary_SameConfigAfterRestart(t *testing.T) {
	ctx := context.Background()
	h := newLibraryHarness(t)
	path := filepath.Join(t.TempDir(), "lib.db")
	db, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"c2", "c1"} {
		row := h.row(id, 1, time.Now().AddDate(0, 6, 0).UTC().Truncate(time.Second))
		ver := row.Active
		ver.CertID, ver.NotBefore, ver.CreatedAt = id, time.Now().Add(-time.Hour), time.Now()
		if err := db.CreateTLSLibraryCert(ctx, store.TLSLibraryCert{ID: id, Name: "corp", CreatedAt: time.Now()}, ver); err != nil {
			t.Fatal(err)
		}
	}
	run := func() string {
		if h.store.lib, err = db.ListTLSLibraryCerts(ctx); err != nil {
			t.Fatal(err)
		}
		c, a := h.controller()
		_, out := h.pass(c, a)
		return out
	}
	before := run()
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if db, err = store.Open(ctx, path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if after := run(); after != before || !strings.Contains(before, "levelrail-library-c1") {
		t.Fatalf("config changed across a restart:\n%s\n%s", before, after)
	}
}
