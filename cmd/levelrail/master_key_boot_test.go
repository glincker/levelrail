package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

func bootTestDB(t *testing.T) *store.DB {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "levelrail.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func seedWrappedDEK(t *testing.T, db *store.DB, mk *secrets.MasterKey) {
	t.Helper()
	_, wrapped, err := mk.GenerateDEK()
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveServiceDEK(context.Background(), "web", wrapped); err != nil {
		t.Fatal(err)
	}
}

func TestBootMasterKeyMissingWithDEKsKeepsBootingAndRecords(t *testing.T) {
	t.Setenv("APP_MASTER_KEY", "")
	dataDir := t.TempDir()
	db := bootTestDB(t)
	orig, _ := secrets.GenerateMasterKey()
	seedWrappedDEK(t, db, orig)
	mgr, _, err := loadSecretsManager(db, dataDir)
	if err != nil || mgr == nil {
		t.Fatalf("boot must continue as before: mgr = %v, err = %v", mgr, err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, masterKeyFilename)); err != nil {
		t.Fatalf("new key file not written: %v", err)
	}
	fp, err := db.MasterKeyMissingFP(context.Background())
	if err != nil || fp != mgr.MasterFingerprint() {
		t.Fatalf("missing key record = %q, %v; want %q", fp, err, mgr.MasterFingerprint())
	}
}

func TestBootMasterKeyHealthyRecordsNothing(t *testing.T) {
	t.Setenv("APP_MASTER_KEY", "")
	dataDir := t.TempDir()
	db := bootTestDB(t)
	if _, _, err := loadSecretsManager(db, dataDir); err != nil {
		t.Fatalf("fresh install: %v", err)
	}
	mk, _, err := loadOrGenerateMasterKey(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	seedWrappedDEK(t, db, mk)
	if _, _, err := loadSecretsManager(db, dataDir); err != nil {
		t.Fatalf("restart with matching key: %v", err)
	}
	if fp, err := db.MasterKeyMissingFP(context.Background()); err != nil || fp != "" {
		t.Fatalf("healthy boot recorded a missing key: %q, %v", fp, err)
	}
}
