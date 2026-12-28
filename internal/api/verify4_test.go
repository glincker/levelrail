package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestSSOEnforcementAppliesStoredDomains(t *testing.T) {
	h := newSAMLHarness(t, nil)
	saml := storeUserWithAbilitiesForTest(t, h.db, "dev@example.com", []string{"read"})
	if err := h.rt.linkSAML(context.Background(), saml, h.libID(), "nid-dev"); err != nil {
		t.Fatal(err)
	}
	narrowed := map[string]any{"name": "Okta", "enabled": true, "allowed_domains": []string{"other.test"},
		"idp_entity_id": samlTestIDP, "idp_sso_url": samlTestIDPSSO, "idp_certificates": h.idp.CertPEM()}
	if rec := h.admin2(http.MethodPut, "/api/v1/sso/saml/connections/"+h.connID, narrowed); rec.Code != http.StatusOK {
		t.Fatalf("narrow before enforcing: %d %s", rec.Code, rec.Body)
	}
	rec := h.admin2(http.MethodPut, "/api/v1/sso/settings", map[string]any{"enforce_sso": true})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "dev@example.com") {
		t.Fatalf("enforce: %d %s", rec.Code, rec.Body)
	}
}

func TestBackupScheduleChangesByAgentsAreHeld(t *testing.T) {
	t.Parallel()
	for _, pattern := range []string{
		"POST /api/v1/databases/{name}/backup-schedule/pause",
		"POST /api/v1/apps/{name}/volumes/{volume}/backup-schedule/pause",
		"POST /api/v1/apps/{name}/compose-db-services/{service}/backup-schedule/pause",
	} {
		if !isDestructiveAgentRequest(agentRequest{Method: http.MethodPost, Pattern: pattern, Ability: AbilityWriteSensitive}) {
			t.Errorf("%s is not held", pattern)
		}
	}
}
