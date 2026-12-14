package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestSecretExpirySetListClear(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveServiceDEK(ctx, "web", []byte("dek")); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveSecretValue(ctx, "web", "API_KEY", []byte("ct")); err != nil {
		t.Fatal(err)
	}
	if err := db.SetSecretExpiry(ctx, "web", "MISSING", &time.Time{}); !errors.Is(err, ErrSecretValueNotFound) {
		t.Fatalf("missing key error = %v", err)
	}
	soon := time.Now().Add(3 * 24 * time.Hour).UTC().Truncate(time.Second)
	if err := db.SetSecretExpiry(ctx, "web", "API_KEY", &soon); err != nil {
		t.Fatal(err)
	}
	keys, err := db.ListSecretKeys(ctx, "web")
	if err != nil || len(keys) != 1 || keys[0].ExpiresAt == nil || !keys[0].ExpiresAt.Equal(soon) {
		t.Fatalf("keys = %+v err = %v", keys, err)
	}
	if rows, _ := db.ListExpiringSecrets(ctx, time.Now().Add(24*time.Hour), 10); len(rows) != 0 {
		t.Fatalf("outside window = %+v", rows)
	}
	rows, err := db.ListExpiringSecrets(ctx, time.Now().Add(14*24*time.Hour), 10)
	if err != nil || len(rows) != 1 || rows[0].App != "web" || rows[0].WarnedDays != nil {
		t.Fatalf("rows = %+v err = %v", rows, err)
	}
	if err := db.MarkSecretExpiryWarned(ctx, "web", "API_KEY", 7); err != nil {
		t.Fatal(err)
	}
	rows, _ = db.ListExpiringSecrets(ctx, time.Now().Add(14*24*time.Hour), 10)
	if rows[0].WarnedDays == nil || *rows[0].WarnedDays != 7 {
		t.Fatalf("warned = %v", rows[0].WarnedDays)
	}
	if err := db.SetSecretExpiry(ctx, "web", "API_KEY", nil); err != nil {
		t.Fatal(err)
	}
	if rows, _ = db.ListExpiringSecrets(ctx, time.Now().Add(14*24*time.Hour), 10); len(rows) != 0 {
		t.Fatalf("after clear = %+v", rows)
	}
}
