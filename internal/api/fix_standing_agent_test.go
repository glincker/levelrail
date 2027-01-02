package api

import (
	"net/http"
	"testing"
)

func TestAgentStandingFixApprovalIsHeld(t *testing.T) {
	env := newProxyTestEnv(t)
	token := rootAgentUnderApproval(t, env.rt, env.db, env.cookie)
	rec := gateDo(env.rt, http.MethodPut, "/api/v1/fixes/standing", token, `{"fix_id":"certs.renew","enabled":true}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202: %s", rec.Code, rec.Body.String())
	}
}
