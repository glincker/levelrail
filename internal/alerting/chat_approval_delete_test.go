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
