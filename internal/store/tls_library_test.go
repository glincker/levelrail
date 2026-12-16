package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestTLSLibraryStoreCRUDAndVersions(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	ver := func(n int) TLSLibraryVersion {
		return TLSLibraryVersion{CertID: "c1", Version: n, SANs: []string{"*.example.com"}, Issuer: "Corp CA",
			NotBefore: now, NotAfter: now.AddDate(0, 0, 90*n), Fingerprint: "fp", CreatedAt: now, SecretRef: TLSLibrarySecretsKey("c1", n, "x")}
	}
	if err := db.CreateTLSLibraryCert(ctx, TLSLibraryCert{ID: "c1", Name: "corp", CreatedAt: now, CreatedBy: "admin"}, ver(1)); err != nil {
		t.Fatalf("create: %v", err)
	}
	for _, n := range []int{2, 3} {
		if err := db.AddTLSLibraryVersion(ctx, ver(n)); err != nil {
			t.Fatalf("add v%d: %v", n, err)
		}
	}
	if err := db.AddTLSLibraryVersion(ctx, ver(3)); !errors.Is(err, ErrTLSLibraryVersionExists) {
		t.Fatalf("duplicate version err = %v, want ErrTLSLibraryVersionExists", err)
	}
	got, found, err := db.GetTLSLibraryCert(ctx, "c1")
	if err != nil || !found || got.ActiveVersion != 3 || got.Active.SecretRef != "tls-library/c1/v3-x" || got.Active.SANs[0] != "*.example.com" || got.Status != TLSLibraryStatusActive {
		t.Fatalf("get = %+v found=%v err=%v", got, found, err)
	}
	if err := db.SetTLSLibraryActiveVersion(ctx, "c1", 1); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if err := db.SetTLSLibraryActiveVersion(ctx, "c1", 9); err == nil {
		t.Fatal("activating a missing version succeeded")
	}
	prunable, err := db.PrunableTLSLibraryVersions(ctx, "c1", 1)
	if err != nil || len(prunable) != 1 || prunable[0].Version != 2 {
		t.Fatalf("prune keeps newest and active: prunable=%v err=%v", prunable, err)
	}
	if err := db.DeleteTLSLibraryVersion(ctx, "c1", 2); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteTLSLibraryVersion(ctx, "c1", 1); err != nil {
		t.Fatal(err)
	}
	vs, err := db.ListTLSLibraryVersions(ctx, "c1")
	if err != nil || len(vs) != 2 || vs[0].Version != 3 || vs[1].Version != 1 {
		t.Fatalf("versions = %+v err=%v", vs, err)
	}
	list, err := db.ListTLSLibraryCerts(ctx)
	if err != nil || len(list) != 1 || list[0].Active.Version != 1 {
		t.Fatalf("list = %+v err=%v", list, err)
	}
	if err := db.DeleteTLSLibraryCert(ctx, "c1"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, found, _ := db.GetTLSLibraryCert(ctx, "c1"); found {
		t.Fatal("found after delete")
	}
	if vs, _ := db.ListTLSLibraryVersions(ctx, "c1"); len(vs) != 0 {
		t.Fatalf("versions left after delete: %v", vs)
	}
}
