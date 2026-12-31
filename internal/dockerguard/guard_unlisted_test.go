package dockerguard

import (
	"net/http"
	"testing"
)

func TestGuardAuditRecordsUnlistedPath(t *testing.T) {
	h := startGuard(t, ModeAudit)
	resp, err := h.raw().Do(rawRequest(t, http.MethodPost, "/v1.47/plugins/pull", ""))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if n := len(h.daemon.requests()); n != 1 {
		t.Fatalf("daemon saw %d requests, want 1", n)
	}
	if d := h.waitDecisions(t, 1)[0]; d.Denied || d.Rule() != RuleEndpointNotAllowed || d.Action() != ActionWouldDeny {
		t.Fatalf("decision = %+v, want would_deny for an unlisted endpoint", d)
	}
}
