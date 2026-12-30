package store

import (
	"context"
	"testing"
)

func TestDomainClientCert_NeedsAnOwnerAndRoundTrips(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	if err := db.SetDomainClientCert(ctx, "nobody.example.com", "ca"); err == nil {
		t.Fatal("set on a domain with no owner succeeded")
	}
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "nginx", Port: 80, Domains: []string{"app.example.com"}}); err != nil {
		t.Fatalf("save service: %v", err)
	}
	if err := db.SetDomainClientCert(ctx, "app.example.com", "ca"); err != nil {
		t.Fatalf("set: %v", err)
	}
	got, err := db.ListDomainClientCerts(ctx)
	if err != nil || len(got) != 1 || got[0].CAPEM != "ca" {
		t.Fatalf("list = %+v, %v", got, err)
	}
	if err := db.DeleteDomainClientCert(ctx, "app.example.com"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, found, err := db.GetDomainClientCert(ctx, "app.example.com"); err != nil || found {
		t.Fatalf("after delete found = %v, %v", found, err)
	}
}
