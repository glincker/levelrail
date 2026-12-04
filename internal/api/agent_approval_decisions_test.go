package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestAgentTokensCannotDecideApprovals(t *testing.T) {
	rt, db, tokens := gateFixture(t, "admin", []string{"dev", "production", "custom"})
	seedProtectedDeployFixture(t, db)

	rec := gateDo(rt, "POST", "/api/v1/apps/web/deploys", tokens["agent-write"], `{"image":"`+requestPendingApprovalImage+`","confirm":true}`)
	var result deployTriggerResult
	if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &result) != nil || result.PendingApproval == nil {
		t.Fatalf("agent request = %d %s", rec.Code, rec.Body.String())
	}
	base := "/api/v1/deploy-approvals/" + result.PendingApproval.ID

	for _, who := range []string{"agent-write", "agent-root"} {
		for _, verb := range []string{"/approve", "/reject"} {
			if rec := gateDo(rt, "POST", base+verb, tokens[who], ""); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s = %d %s", who, verb, rec.Code, rec.Body.String())
			}
		}
	}
	entries, err := db.ListAuditEntries(context.Background(), 50, nil, store.AuditEntryFilter{AgentName: "claude-root"})
	if err != nil || len(entries) != 2 || entries[0].StatusCode != http.StatusForbidden {
		t.Errorf("audit entries = %+v, err %v", entries, err)
	}
	if rec := gateDo(rt, "POST", base+"/reject", tokens["human-root"], ""); rec.Code != http.StatusOK {
		t.Errorf("human reject = %d %s", rec.Code, rec.Body.String())
	}
}
