package alerting

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestApprovalIntroText_NamesWhatADeleteRemoves(t *testing.T) {
	text := approvalIntroText(NotifySlack, ApprovalRequestInfo{ServiceName: "web", Action: store.DeployApprovalActionDeleteApp, RequestedBy: "Sam", AlsoRemoves: []string{"repository webhook", "DNS records"}})
	for _, want := range []string{"Delete approval requested", "repository webhook, DNS records", "data volumes are kept", "Sam"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q: %s", want, text)
		}
	}
	if deploy := approvalIntroText(NotifySlack, ApprovalRequestInfo{ServiceName: "web", Action: store.DeployApprovalActionDeploy, Image: "nginx:1", RequestedBy: "Sam"}); !strings.Contains(deploy, "Deploy approval requested") || strings.Contains(deploy, "removes") {
		t.Errorf("deploy text changed: %s", deploy)
	}
}

func TestApprovalRemovesText_NamesAFunction(t *testing.T) {
	text := approvalIntroText(NotifySlack, ApprovalRequestInfo{ServiceName: "fn", Action: store.DeployApprovalActionDeleteApp, Function: true})
	if !strings.Contains(text, "only the function") || strings.Contains(text, "only the app") {
		t.Errorf("function delete text: %s", text)
	}
}
