package pipeline

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestExprAlertVars(t *testing.T) {
	alert := store.PipelineRun{TriggerKind: TriggerAlert, TriggerPayload: `{"alert_rule":"disk","severity":"critical","app":"web","value":"93.5","fired_at":"2026-01-02T03:04:05Z"}`}
	text := "${{ trigger.alert.name }}|${{ trigger.alert.severity }}|${{ trigger.alert.app }}|${{ trigger.alert.value }}|${{ trigger.alert.fired_at }}"
	def := &Definition{}

	got, err := Interpolate(text, Scope{Vars: runVars(alert, def)})
	if err != nil || got != "disk|critical|web|93.5|2026-01-02T03:04:05Z" {
		t.Errorf("alert run = %q, %v", got, err)
	}
	webhook := alert
	webhook.TriggerKind = TriggerWebhook
	got, err = Interpolate(text, Scope{Vars: runVars(webhook, def)})
	if err != nil || got != "||||" {
		t.Errorf("webhook run = %q, %v, want empty values", got, err)
	}
	body, env, err := InterpolateScript("echo ${{ trigger.alert.name }}", Scope{Vars: runVars(alert, def)})
	if err != nil || strings.Contains(body, "disk") || env["PIPELINE_EXPR_TRIGGER_ALERT_NAME"] != "disk" {
		t.Errorf("script = %q env = %v, %v", body, env, err)
	}
}

func TestValidateAlertFields(t *testing.T) {
	doc := func(step string) []byte {
		return []byte("version: 1\nname: a\njobs:\n  a:\n    image: alpine:3\n    steps:\n      - " + step + "\n")
	}
	if _, issues := Validate(doc("run: echo ${{ trigger.alert.value }}")); len(issues) != 0 {
		t.Errorf("known field: %v", issues)
	}
	for _, step := range []string{"run: echo ${{ trigger.alert.host }}", "run: echo ok\n        if: trigger.alert.nope == 'x'"} {
		if _, issues := Validate(doc(step)); len(issues) != 1 || !strings.Contains(issues[0].Message, "unknown field") {
			t.Errorf("%q: issues = %v, want one unknown field", step, issues)
		}
	}
}
