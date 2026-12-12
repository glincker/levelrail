package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestToAgentActivityTagsApprovalDecisions(t *testing.T) {
	out := toAgentActivity([]store.AuditEntry{
		{ID: "a", Method: "POST", Path: "/api/v1/deploy-approvals/ap1/approve"},
		{ID: "b", Method: "POST", Path: "/api/v1/apps"},
	})
	if out[0].ApprovalID != "ap1" || out[0].ApprovalDecision != "approve" {
		t.Fatalf("approval not tagged: %+v", out[0])
	}
	if out[1].ApprovalID != "" {
		t.Fatalf("plain row tagged: %+v", out[1])
	}
}
