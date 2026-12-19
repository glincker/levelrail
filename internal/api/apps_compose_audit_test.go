package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

// A compose deploy records its project in the audit detail only after the project check passed.
func TestComposeAuditRecordsOnlyAuthorizedProject(t *testing.T) {
	rt, db, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	seedScopeProject(t, db)
	const pinned = "services:\n  web:\n    image: nginx:1\n"
	post := func(app, query string) int {
		return serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/"+app+"/compose"+query, pinned)).Code
	}
	if code := post("audited", "?project_id=nope"); code != http.StatusNotFound {
		t.Fatalf("unknown project = %d, want 404", code)
	}
	if code := post("audited", "?project_id=proj_s"); code != http.StatusOK {
		t.Fatalf("known project = %d, want 200", code)
	}
	entries, err := db.ListAuditEntries(context.Background(), 100, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	var refused, accepted bool
	for _, e := range entries {
		refused = refused || strings.Contains(e.Detail, "nope")
		accepted = accepted || strings.Contains(e.Detail, "proj_s")
	}
	if refused || !accepted {
		t.Fatalf("refused recorded = %v, accepted recorded = %v, want false and true", refused, accepted)
	}
}
