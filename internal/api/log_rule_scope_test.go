package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/alerting"
)

func TestLogRuleScopeOnlyThroughLogAlerts(t *testing.T) {
	req := ruleResource{
		Name: "disk errors", Kind: string(alerting.KindLogPattern), ResourceID: resourceIDForApp("web"),
		LogRule: &alerting.LogRuleConfig{Query: "I/O error", Count: 1, Sources: []string{alerting.LogSourceSyslog}},
	}
	if _, err := req.toRule("x"); err == nil {
		t.Fatal("an app rule accepted sources")
	}
	rule, err := logAlertRule(req, "x")
	if err != nil {
		t.Fatal(err)
	}
	if rule.ResourceID != alerting.LogScopeResource {
		t.Errorf("resource = %q", rule.ResourceID)
	}
	req.Action = "restart_app"
	if _, err := logAlertRule(req, "x"); err == nil {
		t.Error("a scoped rule accepted an app action")
	}
}
