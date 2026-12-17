package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestTLSTrustAnchorStore(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	a := TrustAnchor{ID: "ta_1", Name: "corp", PEM: "pem", Fingerprint: "ab", NotAfter: time.Now().Add(time.Hour), CreatedAt: time.Now()}
	if err := db.SaveTrustAnchor(ctx, a); err != nil {
		t.Fatal(err)
	}
	a.ID = "ta_2"
	if err := db.SaveTrustAnchor(ctx, a); !errors.Is(err, ErrTrustAnchorExists) {
		t.Fatalf("duplicate fingerprint error = %v", err)
	}
	list, err := db.ListTrustAnchors(ctx)
	if err != nil || len(list) != 1 || list[0].Name != "corp" {
		t.Fatalf("list = %v, %v", list, err)
	}
	if ok, err := db.DeleteTrustAnchor(ctx, "ta_1"); err != nil || !ok {
		t.Fatalf("delete = %v, %v", ok, err)
	}
	if ok, _ := db.DeleteTrustAnchor(ctx, "ta_1"); ok {
		t.Fatal("second delete must report missing")
	}
}
