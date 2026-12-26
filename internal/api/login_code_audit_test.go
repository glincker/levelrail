package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestSignInAuditSurvivesAClosedClient(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	rt.auditSignIn(ctx, nil, anonymousSignIn("u1"), store.AuditActionLoginCodeDeny, loginCodeAuditPrefix+"c1", http.StatusNoContent)
	entries, err := db.ListAuditEntries(t.Context(), 10, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Action != store.AuditActionLoginCodeDeny {
		t.Fatalf("entries = %+v, want the denial", entries)
	}
}
