package policy

import (
	"testing"
	"time"
)

func TestApplyExceptions(t *testing.T) {
	t.Parallel()
	now := time.Now()
	vs := []Violation{{Rule: RuleForbidLatestTag}, {Rule: RuleRequireLimits}, {Rule: RuleRequireSignature}}
	ex := []Exception{
		{Rule: RuleForbidLatestTag, ExpiresAt: now.Add(time.Second)},
		{Rule: RuleRequireLimits, ExpiresAt: now},
		{Rule: RuleRequireSignature, ExpiresAt: now.Add(time.Hour)},
		{Rule: "unknown", ExpiresAt: now.Add(time.Hour)},
	}
	open, excepted := ApplyExceptions(vs, ex, now)
	if len(open) != 2 || open[0].Rule != RuleRequireLimits || len(excepted) != 1 || excepted[0].Rule != RuleForbidLatestTag {
		t.Fatalf("open = %+v, excepted = %+v", open, excepted)
	}
}

func TestPresetsAreValid(t *testing.T) {
	t.Parallel()
	for _, p := range Presets() {
		if err := Validate(p.Rules); err != nil {
			t.Errorf("%s: %v", p.ID, err)
		}
	}
}

func TestHardeningRules(t *testing.T) {
	t.Parallel()
	off, open := false, ""
	set := Set{RuleRequireReadOnlyRoot: {Mode: ModeEnforce}, RuleRequireEgressPolicy: {Mode: ModeWarn}}
	if got := Evaluate(set, Subject{}); len(got) != 0 {
		t.Errorf("unchecked subject flagged: %+v", got)
	}
	if got := Evaluate(set, Subject{ReadOnlyRootfs: &off, EgressMode: &open}); len(got) != 2 {
		t.Errorf("got %+v", got)
	}
	allow := EgressAllowlist
	if got := Evaluate(set, Subject{EgressMode: &allow}); len(got) != 0 {
		t.Errorf("allowlist: %+v", got)
	}
	if err := Validate(Set{RuleRequireEgressPolicy: {Mode: ModeWarn, Values: []string{"x"}}}); err == nil {
		t.Error("the egress rule takes no values")
	}
}
