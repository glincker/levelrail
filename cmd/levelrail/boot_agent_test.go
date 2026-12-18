package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

type agentCAFixture struct {
	dir string
	db  *store.DB
	mgr *secrets.Manager
	log *slog.Logger
}

func newAgentCAFixture(t *testing.T) agentCAFixture {
	t.Helper()
	db := bootTestDB(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	return agentCAFixture{dir: t.TempDir(), db: db, mgr: secrets.NewManager(db, mk), log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func (f agentCAFixture) load(t *testing.T, mgr *secrets.Manager) (*agent.CA, error) {
	t.Helper()
	return loadOrGenerateAgentCA(context.Background(), f.log, f.dir, mgr, f.db)
}

func (f agentCAFixture) writePlain(t *testing.T) *agent.CA {
	t.Helper()
	ca, err := agent.GenerateCA()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.dir, agentCACertFilename), ca.CertPEM(), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.dir, agentCAKeyFilename), ca.KeyPEM(), 0o600); err != nil {
		t.Fatal(err)
	}
	return ca
}

func TestAgentCAPlainKeyMigratesAndFileIsKept(t *testing.T) {
	f := newAgentCAFixture(t)
	orig := f.writePlain(t)
	ca, err := f.load(t, f.mgr)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(ca.CertPEM(), orig.CertPEM()) {
		t.Fatal("migration replaced the CA")
	}
	sealed, err := f.mgr.Resolve(context.Background(), agentCAKeyService, agentCAKeyEnvKey)
	if err != nil || sealed != string(orig.KeyPEM()) {
		t.Fatalf("sealed key not stored: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.dir, agentCAKeyFilename)); err != nil {
		t.Fatalf("plain key file must be kept: %v", err)
	}
}

func TestAgentCAPlainKeyKeptWhenSealFails(t *testing.T) {
	f := newAgentCAFixture(t)
	f.writePlain(t)
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := f.load(t, f.mgr); err == nil {
		t.Fatal("want an error when the sealed store is unavailable")
	}
	if _, err := os.Stat(filepath.Join(f.dir, agentCAKeyFilename)); err != nil {
		t.Fatalf("plain key file must be kept: %v", err)
	}
}

func TestAgentCACorruptSealedKeyErrorsWithoutRegenerating(t *testing.T) {
	f := newAgentCAFixture(t)
	first, err := f.load(t, f.mgr)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.SaveSecretValue(context.Background(), agentCAKeyService, agentCAKeyEnvKey, []byte("corrupt")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.load(t, f.mgr); err == nil {
		t.Fatal("want a hard error on an unreadable sealed key")
	}
	cert, err := os.ReadFile(filepath.Join(f.dir, agentCACertFilename))
	if err != nil || !bytes.Equal(cert, first.CertPEM()) {
		t.Fatal("CA certificate was replaced after a failed read")
	}
}

func TestAgentCABothMissingCreatesOnce(t *testing.T) {
	f := newAgentCAFixture(t)
	first, err := f.load(t, f.mgr)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(f.dir, agentCAKeyFilename)); !os.IsNotExist(err) {
		t.Fatalf("no plain key file may be written with a master key: %v", err)
	}
	second, err := f.load(t, f.mgr)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first.CertPEM(), second.CertPEM()) {
		t.Fatal("second boot created a new CA")
	}
}

func TestAgentCALoadsAfterMasterKeyRotation(t *testing.T) {
	f := newAgentCAFixture(t)
	first, err := f.load(t, f.mgr)
	if err != nil {
		t.Fatal(err)
	}
	next, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.mgr.RotateMasterKey(context.Background(), next.String()); err != nil {
		t.Fatal(err)
	}
	ca, err := f.load(t, secrets.NewManager(f.db, next))
	if err != nil {
		t.Fatalf("CA must load after rotation: %v", err)
	}
	if !bytes.Equal(ca.CertPEM(), first.CertPEM()) {
		t.Fatal("rotation changed the CA")
	}
}

func TestAgentCASealedKeyWithoutMasterKeyErrors(t *testing.T) {
	f := newAgentCAFixture(t)
	if _, err := f.load(t, f.mgr); err != nil {
		t.Fatal(err)
	}
	if _, err := f.load(t, nil); err == nil {
		t.Fatal("want a hard error instead of a fresh plain CA")
	}
}

type enrolledStore struct{ *store.DB }

func (enrolledStore) ListNodes(context.Context) ([]store.Node, error) {
	return []store.Node{{ID: "n1", CertFingerprint: "fp"}}, nil
}

func TestAgentCASealedKeyWithoutCertRecoversOnlyBeforeEnrollment(t *testing.T) {
	f := newAgentCAFixture(t)
	first, err := f.load(t, f.mgr)
	if err != nil {
		t.Fatal(err)
	}
	certPath := filepath.Join(f.dir, agentCACertFilename)
	if err := os.Remove(certPath); err != nil {
		t.Fatal(err)
	}
	if _, err := loadOrGenerateAgentCA(context.Background(), f.log, f.dir, f.mgr, enrolledStore{f.db}); err == nil {
		t.Fatal("want a hard error while nodes are enrolled")
	}
	ca, err := f.load(t, f.mgr)
	if err != nil {
		t.Fatalf("never-enrolled install must recover: %v", err)
	}
	if bytes.Equal(ca.CertPEM(), first.CertPEM()) {
		t.Fatal("want a rebuilt CA")
	}
	if _, err := f.load(t, f.mgr); err != nil {
		t.Fatalf("rebuilt cert and stored key must match: %v", err)
	}
}

func TestAgentCAPlainKeyDifferingFromSealedErrors(t *testing.T) {
	f := newAgentCAFixture(t)
	f.writePlain(t)
	if _, err := f.load(t, f.mgr); err != nil {
		t.Fatal(err)
	}
	other, err := agent.GenerateCA()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.dir, agentCAKeyFilename), other.KeyPEM(), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.load(t, f.mgr); err == nil {
		t.Fatal("want an error when the kept plain key differs from the stored key")
	}
}

func TestAgentCAConcurrentFirstBootsAgree(t *testing.T) {
	f := newAgentCAFixture(t)
	certs := make([][]byte, 4)
	var wg sync.WaitGroup
	for i := range certs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ca, err := loadOrGenerateAgentCA(context.Background(), f.log, f.dir, f.mgr, f.db)
			if err != nil {
				t.Error(err)
				return
			}
			certs[i] = ca.CertPEM()
		}()
	}
	wg.Wait()
	for _, c := range certs[1:] {
		if !bytes.Equal(c, certs[0]) {
			t.Fatal("concurrent first boots created different CAs")
		}
	}
	if _, err := f.load(t, f.mgr); err != nil {
		t.Fatalf("stored key and cert must match: %v", err)
	}
}

func TestEscrowReaderIncludesSealedAgentCAKey(t *testing.T) {
	f := newAgentCAFixture(t)
	ca, err := f.load(t, f.mgr)
	if err != nil {
		t.Fatal(err)
	}
	caKey := func() ([]byte, error) { return readAgentCAKey(context.Background(), f.mgr, f.dir) }
	got, err := escrowMaterialReader("", f.dir, func(string) string { return "mk" }, nil, caKey)()
	if err != nil {
		t.Fatal(err)
	}
	if got.Files[agentCAKeyFilename] != string(ca.KeyPEM()) || got.Files[agentCACertFilename] != string(ca.CertPEM()) {
		t.Fatal("escrow bundle is missing the sealed CA pair")
	}
}

func TestAgentCARebuildKeepsTheOldSealedKeyAndEarlierReplacedFile(t *testing.T) {
	f := newAgentCAFixture(t)
	ctx := context.Background()
	old, err := agent.GenerateCA()
	if err != nil {
		t.Fatal(err)
	}
	if err := sealAgentCAKey(ctx, f.mgr, old.KeyPEM()); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	if err := keepReplacedSealedKey(ctx, f.mgr, now); err != nil {
		t.Fatal(err)
	}
	got, err := f.mgr.Resolve(ctx, agentCAKeyService, agentCAKeyEnvKey+"_replaced_"+now.Format("20060102T150405.000000000Z"))
	if err != nil || got != string(old.KeyPEM()) {
		t.Fatalf("kept sealed key mismatch (err %v)", err)
	}

	keyPath := filepath.Join(f.dir, agentCAKeyFilename)
	if p := replacedKeyPath(keyPath, now); p != keyPath+".replaced" {
		t.Fatalf("first set aside path = %s", p)
	}
	if err := os.WriteFile(keyPath+".replaced", []byte("earlier"), 0o600); err != nil {
		t.Fatal(err)
	}
	if p := replacedKeyPath(keyPath, now); p == keyPath+".replaced" {
		t.Fatal("an existing .replaced file would be overwritten")
	}
}

func TestAgentCARebuildSetsTheOrphanCertificateAside(t *testing.T) {
	f := newAgentCAFixture(t)
	f.writePlain(t)
	if err := os.Remove(filepath.Join(f.dir, agentCAKeyFilename)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.load(t, f.mgr); err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.dir, agentCACertFilename+".replaced")); err != nil {
		t.Fatalf("orphan certificate not kept aside: %v", err)
	}
	if _, err := f.load(t, f.mgr); err != nil {
		t.Fatalf("second boot: %v", err)
	}
}
