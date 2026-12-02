package api

import (
	"net/http"
	"strings"
	"testing"
)

const iacBlankRequiredDoc = `version: 1
kind: App
metadata: {name: web}
spec:
  service:
    build: {type: image, image: "img:v1"}
    port: 3000
    env:
      PORT: ""
`

// IaC apply loops back through the app routes, so the env contract guard must stop it there.
func TestIaCApplyHonoursEnvContractBlock(t *testing.T) {
	f := newEnvFixture(t)
	requireEnvKey(t, f.db, "PORT")
	setEnvContractMode(f.rt, f.db, "block")

	rec := f.serve(authedRequest(t, f.cookie, http.MethodPost, "/api/v1/apply", iacRequestBody(t, iacBlankRequiredDoc, nil)))
	if rec.Code == http.StatusOK && !strings.Contains(rec.Body.String(), "env_contract") && !strings.Contains(rec.Body.String(), "required env") {
		t.Fatalf("apply did not report the contract block: %s", rec.Body.String())
	}
	svc, _ := f.db.GetDesiredService(t.Context(), "web")
	if svc.Env["PORT"] != "3000" {
		t.Fatalf("IaC apply blanked a required key: %v (%s)", svc.Env, rec.Body.String())
	}
}
