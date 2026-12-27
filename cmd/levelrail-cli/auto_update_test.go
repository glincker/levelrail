package main

import (
	"io"
	"testing"
)

func TestAutoUpdateAllowed(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	oldTTY, oldCI := autoUpdateTerminal, forceCI
	t.Cleanup(func() { autoUpdateTerminal, forceCI = oldTTY, oldCI })
	forceCI = false
	tty := true
	autoUpdateTerminal = func() bool { return tty }
	env := map[string]string{}
	lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok }

	if !autoUpdateAllowed("lr", []string{"apps", "list"}, lookup) {
		t.Fatal("a plain interactive command should be allowed")
	}
	for _, args := range [][]string{
		nil, {"version"}, {"update"}, {"config", "get", "auto-update"}, {"--profile", "p", "update"},
		{"apps", "list", "--json"}, {"apps", "list", "-o", "yaml"}, {"apps", "list", "--output=yaml"},
		{"apps", "list", "--query", "x"}, {"apps", "list", "--non-interactive"}, {"apps", "list", "--no-input"},
	} {
		if autoUpdateAllowed("lr", args, lookup) {
			t.Errorf("args %q should be refused", args)
		}
	}
	env["CI"] = "true"
	if autoUpdateAllowed("lr", []string{"apps", "list"}, lookup) {
		t.Error("CI should be refused")
	}
	delete(env, "CI")
	tty = false
	if autoUpdateAllowed("lr", []string{"apps", "list"}, lookup) {
		t.Error("a non terminal should be refused")
	}
}

func TestConfigAutoUpdateSetting(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if code := runConfigSet("lr", []string{"auto-update", "sometimes"}, io.Discard, io.Discard); code != exitValidation {
		t.Fatalf("invalid value code = %d", code)
	}
	if got := readSetting("lr", settingAutoUpdate); got != "" {
		t.Fatalf("default = %q, want unset", got)
	}
	if code := runConfigSet("lr", []string{"auto-update", "ask"}, io.Discard, io.Discard); code != exitOK {
		t.Fatalf("set code = %d", code)
	}
	if got := readSetting("lr", settingAutoUpdate); got != "ask" {
		t.Fatalf("setting = %q", got)
	}
}
