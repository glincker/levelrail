package ingress

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// A forced renew deletes the stored certificate first, so the next write must
// still be recorded as a renewal and the mark must not leak to a later write.
func TestSQLiteStorage_Store_ForcedRenewIsRecordedAsRenewed(t *testing.T) {
	ctx := context.Background()
	db := openAuditTestDB(t)
	storage := NewSQLiteStorage(db, nil).WithAuditRecorder(db)
	const certKey = "certificates/acme-v02.api.letsencrypt.org-directory/renew.example.com/renew.example.com.crt"

	MarkForcedRenew("renew.example.com", time.Minute)
	if err := storage.Store(ctx, certKey, []byte("leaf-new")); err != nil {
		t.Fatalf("Store error = %v", err)
	}
	if err := storage.Delete(ctx, certKey); err != nil {
		t.Fatalf("Delete error = %v", err)
	}
	if err := storage.Store(ctx, certKey, []byte("leaf-first")); err != nil {
		t.Fatalf("Store error = %v", err)
	}

	entries, err := db.ListAuditEntries(ctx, 10, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatalf("ListAuditEntries error = %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("len(entries) = %d, want 2", len(entries))
	}
	if entries[1].Ability != CertEventAbilityRenewed {
		t.Errorf("forced renew write: Ability = %q, want %q", entries[1].Ability, CertEventAbilityRenewed)
	}
	if entries[0].Ability != CertEventAbilityIssued {
		t.Errorf("later write after delete: Ability = %q, want %q", entries[0].Ability, CertEventAbilityIssued)
	}
}
