package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestTLSLibraryRequestStoreRoundTrip(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	req := TLSLibraryRequest{ID: "r1", Name: "corp", SANs: []string{"a.example.com", "*.example.com"}, KeyAlgorithm: "ecdsa-p256",
		CSRPEM: "csr", SecretRef: TLSLibrarySecretsKey("c1", 1, "x"), CreatedBy: "admin", CreatedAt: now}
	if err := db.CreateTLSLibraryRequest(ctx, req); err != nil {
		t.Fatalf("create: %v", err)
	}
	got, found, err := db.GetTLSLibraryRequest(ctx, "r1")
	if err != nil || !found || got.Status != TLSLibraryRequestPending || got.SecretRef != req.SecretRef || len(got.SANs) != 2 || !got.CreatedAt.Equal(now) {
		t.Fatalf("get = %+v found=%t err=%v", got, found, err)
	}
	cert := TLSLibraryCert{ID: "c1", Name: "corp", CreatedAt: now}
	ver := TLSLibraryVersion{Version: 1, SANs: req.SANs, NotBefore: now, NotAfter: now.AddDate(0, 1, 0), CreatedAt: now, SecretRef: req.SecretRef}
	if err := db.CompleteTLSLibraryRequest(ctx, "r1", cert, ver); err != nil {
		t.Fatalf("complete: %v", err)
	}
	if err := db.CompleteTLSLibraryRequest(ctx, "r1", TLSLibraryCert{ID: "c2", CreatedAt: now}, ver); !errors.Is(err, ErrTLSLibraryRequestNotPending) {
		t.Fatalf("second complete = %v", err)
	}
	if err := db.CancelTLSLibraryRequest(ctx, "r1"); !errors.Is(err, ErrTLSLibraryRequestNotPending) {
		t.Fatalf("cancel completed = %v", err)
	}
	list, err := db.ListTLSLibraryRequests(ctx)
	if err != nil || len(list) != 1 || list[0].CompletedCertID != "c1" {
		t.Fatalf("list = %+v err=%v", list, err)
	}
	if _, found, _ := db.GetTLSLibraryCert(ctx, "c2"); found {
		t.Fatal("refused completion left a certificate behind")
	}
}
