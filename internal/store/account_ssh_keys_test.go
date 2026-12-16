package store

import (
	"context"
	"errors"
	"testing"
)

func TestAccountSSHKeys(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	k := AccountSSHKey{Name: "Laptop", PublicKey: "ssh-ed25519 AAAA", KeyType: "ssh-ed25519", Fingerprint: "SHA256:x"}
	made, err := db.CreateAccountSSHKey(ctx, k)
	if err != nil || made.ID == "" {
		t.Fatalf("create: %v", err)
	}
	dup := k
	dup.Name = "laptop"
	dup.Fingerprint = "SHA256:y"
	if _, err := db.CreateAccountSSHKey(ctx, dup); !errors.Is(err, ErrSSHKeyConflict) {
		t.Fatalf("name clash should conflict, got %v", err)
	}
	if keys, err := db.ListAccountSSHKeys(ctx); err != nil || len(keys) != 1 {
		t.Fatalf("list: %v %d", err, len(keys))
	}
	if _, err := db.DeleteAccountSSHKey(ctx, made.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DeleteAccountSSHKey(ctx, made.ID); !errors.Is(err, ErrSSHKeyNotFound) {
		t.Fatalf("second delete: %v", err)
	}
}
