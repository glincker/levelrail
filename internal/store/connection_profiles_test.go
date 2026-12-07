package store

import (
	"context"
	"errors"
	"testing"
)

func TestConnectionProfileLifecycle(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	id, err := NewConnectionProfileID()
	if err != nil {
		t.Fatal(err)
	}
	p := ConnectionProfile{ID: id, Name: "edge-1", Host: "203.0.113.9", Port: 22, Provider: "ssh", Labels: map[string]string{"pool": "edge"}}
	if err := db.CreateConnectionProfile(ctx, p); err != nil {
		t.Fatalf("Create: %v", err)
	}
	dup := p
	dup.ID = id + "x"
	if err := db.CreateConnectionProfile(ctx, dup); !errors.Is(err, ErrConnectionProfileExists) {
		t.Fatalf("duplicate name error = %v", err)
	}
	p.Host = "203.0.113.10"
	if err := db.UpdateConnectionProfile(ctx, p); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if err := db.SetConnectionProfileHolder(ctx, id, "abcd1234abcd1234"); err != nil {
		t.Fatalf("SetHolder: %v", err)
	}
	got, err := db.GetConnectionProfile(ctx, id)
	if err != nil || got.Host != "203.0.113.10" || got.Labels["pool"] != "edge" || got.Holder != "abcd1234abcd1234" {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	if list, err := db.ListConnectionProfiles(ctx); err != nil || len(list) != 1 {
		t.Fatalf("List = %d, %v", len(list), err)
	}
	if err := db.DeleteConnectionProfile(ctx, id); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := db.GetConnectionProfile(ctx, id); !errors.Is(err, ErrConnectionProfileNotFound) {
		t.Fatalf("Get after delete error = %v", err)
	}
}

func TestTrustedInstancesAndReleaseRecords(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	ti := TrustedInstance{KeyID: "k1", PublicKey: "cHVi", Label: "first", AddedBy: "admin"}
	if err := db.SaveTrustedInstance(ctx, ti); err != nil {
		t.Fatal(err)
	}
	ti.Label = "second"
	if err := db.SaveTrustedInstance(ctx, ti); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetTrustedInstance(ctx, "k1")
	if err != nil || got.Label != "first" {
		t.Fatalf("pinning twice must keep the first row: %+v %v", got, err)
	}
	if err := db.DeleteTrustedInstance(ctx, "k1"); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteTrustedInstance(ctx, "k1"); !errors.Is(err, ErrTrustedInstanceNotFound) {
		t.Fatalf("second delete error = %v", err)
	}
	first, err := db.UseReleaseRecordHash(ctx, "h1")
	again, err2 := db.UseReleaseRecordHash(ctx, "h1")
	if err != nil || err2 != nil || !first || again {
		t.Fatalf("release hash first=%v again=%v errs=%v %v", first, again, err, err2)
	}
}
