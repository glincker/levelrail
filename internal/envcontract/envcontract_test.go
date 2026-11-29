package envcontract

import (
	"strings"
	"testing"
)

func TestEvaluate(t *testing.T) {
	const secretish = "hunter2-do-not-leak"
	rules := []Rule{
		{Key: "MISSING", Required: true},
		{Key: "OPTIONAL"},
		{Key: "EMPTY", Required: true},
		{Key: "PORT", Required: true, Format: "port"},
		{Key: "URL", Required: true, Format: "url"},
		{Key: "N", Format: "int"},
		{Key: "B", Format: "bool"},
		{Key: "MODE", Format: "enum:dev,prod"},
		{Key: "TOKEN", Required: true, Secret: true},
		{Key: "REFSECRET", Required: true, Secret: true},
		{Key: "OKPORT", Format: "port"},
	}
	env := Env{
		"EMPTY":     PlainEntry("  "),
		"PORT":      PlainEntry("99999"),
		"URL":       PlainEntry("not a url " + secretish),
		"N":         PlainEntry("x"),
		"B":         PlainEntry("maybe"),
		"MODE":      PlainEntry("staging"),
		"TOKEN":     PlainEntry(secretish),
		"REFSECRET": OpaqueEntry(true),
		"OKPORT":    PlainEntry("8080"),
	}
	got := Evaluate(rules, env)
	want := map[string]Kind{
		"B": KindMalformed, "EMPTY": KindEmpty, "MISSING": KindMissing, "MODE": KindMalformed,
		"N": KindMalformed, "PORT": KindMalformed, "TOKEN": KindNotSecretButSensitive, "URL": KindMalformed,
	}
	if len(got) != len(want) {
		t.Fatalf("got %d violations: %+v", len(got), got)
	}
	for i, v := range got {
		if want[v.Key] != v.Kind {
			t.Errorf("%s: kind %s, want %s", v.Key, v.Kind, want[v.Key])
		}
		if i > 0 && got[i-1].Key > v.Key {
			t.Errorf("not sorted at %s", v.Key)
		}
	}
	if strings.Contains(Summary(got), secretish) {
		t.Fatal("summary leaked a value")
	}
}

func TestValidFormat(t *testing.T) {
	for f, ok := range map[string]bool{"": true, "url": true, "enum:a,b": true, "enum": false, "regex:x": false} {
		if (ValidFormat(f) == nil) != ok {
			t.Errorf("ValidFormat(%q) ok=%v", f, ok)
		}
	}
}

func TestEvaluateEmptyRequiredSecretRuleStoredPlain(t *testing.T) {
	rules := []Rule{{Key: "TOKEN", Required: true, Secret: true}}
	got := Evaluate(rules, Env{"TOKEN": PlainEntry("")})
	if len(got) != 1 || got[0].Kind != KindEmpty {
		t.Fatalf("got %+v, want one empty violation", got)
	}
}
