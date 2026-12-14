package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/cloudflarehub"
)

func TestCloudflareProtectStatusAndPlan(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	rt.dashboardListenAddr = "0.0.0.0:8080"

	rec := doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/cloudflare/protect/status", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var st cloudflarehub.ProtectStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	critical := false
	for _, f := range st.Findings {
		critical = critical || f.Severity == cloudflarehub.SeverityCritical
	}
	if !critical || len(st.Exposure.PublicPorts) != 1 || st.Exposure.PublicPorts[0] != 8080 || st.Score >= 100 {
		t.Fatalf("exposed dashboard not flagged: %s", rec.Body)
	}

	rec = doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/cloudflare/protect/plan", `{"target":"dashboard","hostname":"panel.example.com","zone":"example.com","access":{}}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("plan without access rule %d: %s", rec.Code, rec.Body)
	}

	rec = doPolicy(t, rt, cookie, http.MethodPost, "/api/v1/cloudflare/protect/plan", `{"target":"dashboard","hostname":"panel.example.com","zone":"example.com","access":{"emails":["me@example.com"]}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("plan %d: %s", rec.Code, rec.Body)
	}
	var plan cloudflarehub.ProtectPlan
	if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil {
		t.Fatal(err)
	}
	kinds := map[string]bool{}
	for _, s := range plan.Steps {
		kinds[s.Kind] = s.Critical
	}
	crit, hasClose := kinds[cloudflarehub.StepClosePorts]
	_, hasVerify := kinds[cloudflarehub.StepVerify]
	if !hasClose || !crit || !hasVerify || len(plan.BypassPaths) == 0 || plan.PlanID == "" || plan.RevertMinutes != 10 {
		t.Fatalf("plan incomplete: %s", rec.Body)
	}
	if strings.Contains(rec.Body.String(), "token\":\"") {
		t.Fatalf("plan leaks a token: %s", rec.Body)
	}
}
