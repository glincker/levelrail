package main

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestUnknownCommand_SuggestsClosestVerb(t *testing.T) {
	var out, errb bytes.Buffer
	code := run("levelrail-cli", []string{"depoy"}, &out, &errb, func(string) (string, bool) { return "", false })
	if code != exitUsage {
		t.Fatalf("exit = %d", code)
	}
	for _, want := range []string{"unknown command", "did you mean: levelrail-cli deploy", "--help"} {
		if !strings.Contains(errb.String(), want) {
			t.Errorf("stderr missing %q: %q", want, errb.String())
		}
	}
}

func TestUnknownFlag_SuggestsClosestFlag(t *testing.T) {
	var out, errb bytes.Buffer
	code := run("levelrail-cli", []string{"apps", "create", "--nmae", "x"}, &out, &errb, func(string) (string, bool) { return "", false })
	if code == exitOK {
		t.Fatalf("want failure")
	}
	if !strings.Contains(errb.String(), "did you mean: --name") {
		t.Errorf("stderr missing flag suggestion: %q", errb.String())
	}
}

func TestEmptyHint_NamesNextStep(t *testing.T) {
	var b bytes.Buffer
	printAppsTable(&b, nil)
	if !strings.Contains(b.String(), "no apps yet: run") || !strings.Contains(b.String(), "apps create") {
		t.Errorf("empty hint = %q", b.String())
	}
}

func TestUnknownCommand_SuggestsNounAndVerb(t *testing.T) {
	var out, errb bytes.Buffer
	code := run("levelrail-cli", []string{"app", "list"}, &out, &errb, func(string) (string, bool) { return "", false })
	if code != exitUsage {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(errb.String(), "did you mean: levelrail-cli apps list?") {
		t.Errorf("stderr = %q", errb.String())
	}
}

func TestSuggest_FlagsAndValues(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	env := envMap()
	now := time.Now()

	var out, errb bytes.Buffer
	run("levelrail-cli", []string{"apps", "create", "--api-ul", "x"}, &out, &errb, env)
	if !strings.Contains(errb.String(), "did you mean: --api-url") {
		t.Errorf("flag suggestion missing: %q", errb.String())
	}

	if got := valueHint("lr", []string{"logs", "wbe"}, "app not found", env, now); got != "" {
		t.Errorf("no cache must give no value hint, got %q", got)
	}
	recordSuggestNames("lr", suggestKey("lr", "default", env), kindApps, []string{"web", "api"}, now)
	got := valueHint("lr", []string{"logs", "wbe"}, "app not found", env, now)
	if !strings.Contains(got, "did you mean: lr logs web?") {
		t.Errorf("value hint = %q", got)
	}
	if got := valueHint("lr", []string{"logs", "wbe"}, "boom", env, now); got != "" {
		t.Errorf("only a not-found error gets a value hint, got %q", got)
	}
	short := func(k string) (string, bool) {
		if k == envSuggestNamesTTL {
			return "1m", true
		}
		return "", false
	}
	if got := valueHint("lr", []string{"logs", "wbe"}, "app not found", short, now.Add(2*time.Minute)); got != "" {
		t.Errorf("expired cache must give no hint, got %q", got)
	}
}
