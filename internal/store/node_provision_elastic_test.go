package store

import (
	"context"
	"testing"
	"time"
)

func elasticRow(id, name, arch, status string) NodeProvision {
	now := time.Now().UTC()
	return NodeProvision{ID: id, Provider: "hetzner", Region: "fsn1", Size: "cx22", Name: name, Role: "build",
		Status: status, Arch: arch, CreatedAt: now, UpdatedAt: now}
}

func TestElasticProvisionPendingUnique(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	if err := db.SaveElasticNodeProvision(ctx, elasticRow("a", "n-a", "linux/arm64", NodeProvisionStatusCreating)); err != nil {
		t.Fatal(err)
	}
	err := db.SaveElasticNodeProvision(ctx, elasticRow("b", "n-b", "linux/arm64", NodeProvisionStatusCreating))
	if !IsNodeProvisionPendingConflict(err) {
		t.Fatalf("second pending create = %v, want conflict", err)
	}
	if err := db.SaveElasticNodeProvision(ctx, elasticRow("c", "n-c", "linux/amd64", NodeProvisionStatusCreating)); err != nil {
		t.Fatalf("other arch: %v", err)
	}
	if err := db.UpdateNodeProvisionStatus(ctx, "a", NodeProvisionStatusReady, "", "", "node1", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveElasticNodeProvision(ctx, elasticRow("d", "n-d", "linux/arm64", NodeProvisionStatusCreating)); err != nil {
		t.Fatalf("after ready the arch is free: %v", err)
	}
	got, err := db.GetNodeProvision(ctx, "a")
	if err != nil || !got.Elastic || got.Arch != "linux/arm64" {
		t.Fatalf("round trip = %+v, %v", got, err)
	}
}

func TestBumpNodeProvisionLeaseCAS(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	if err := db.SaveElasticNodeProvision(ctx, elasticRow("a", "n-a", "linux/arm64", NodeProvisionStatusReady)); err != nil {
		t.Fatal(err)
	}
	if ok, err := db.BumpNodeProvisionLease(ctx, "a", 0); err != nil || !ok {
		t.Fatalf("first bump = %v, %v", ok, err)
	}
	if ok, err := db.BumpNodeProvisionLease(ctx, "a", 0); err != nil || ok {
		t.Fatalf("stale bump = %v, %v, want lost", ok, err)
	}
}
