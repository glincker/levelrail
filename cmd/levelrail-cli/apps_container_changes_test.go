package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestPrintContainerChanges(t *testing.T) {
	var out bytes.Buffer
	printContainerChangesHuman(&out, "cli", apiclient.AppContainerChanges{App: "web", Suspicious: 1, Containers: []apiclient.ContainerChanges{{
		ID: "abc", Name: "web-1", Total: 1, Suspicious: 1,
		Entries: []apiclient.ContainerFileChange{{Path: "/usr/bin/x\x1b[2J", Kind: "added", Suspicious: true, Reasons: []string{"system_binary"}}},
	}}})
	got := out.String()
	if !strings.Contains(got, "cli apps restart web") || !strings.Contains(got, "system_binary") {
		t.Errorf("output = %q", got)
	}
	if strings.Contains(got, "\x1b") {
		t.Errorf("control characters reached the terminal: %q", got)
	}
}

func TestPrintContainerChangesWarnsWhenIncomplete(t *testing.T) {
	var out bytes.Buffer
	printContainerChangesHuman(&out, "cli", apiclient.AppContainerChanges{App: "web", Status: "incomplete", Unchecked: 3})
	if got := out.String(); !strings.Contains(got, "WARNING: incomplete check, 3") || !strings.Contains(got, "not proof") {
		t.Errorf("output = %q", got)
	}
}

func TestPrintLockdownSuggestion(t *testing.T) {
	var out bytes.Buffer
	printLockdown(&out, apiclient.LockdownSuggestion{Available: true, Tmpfs: []string{"/tmp"}, Volumes: []string{"/data"}})
	printLockdown(&out, apiclient.LockdownSuggestion{Reason: "too_young", AgeSeconds: 60, MinAgeSeconds: 3600})
	got := out.String()
	for _, want := range []string{"tmpfs: /tmp", "volume: /data", "1m0s", "1h0m0s"} {
		if !strings.Contains(got, want) {
			t.Errorf("output %q lacks %q", got, want)
		}
	}
}

func TestLockdownApplyAsksFirstAndRefuses(t *testing.T) {
	var stdout, stderr bytes.Buffer
	for name, s := range map[string]apiclient.LockdownSuggestion{
		"unconfirmed": {Available: true, Tmpfs: []string{"/run"}},
		"unavailable": {Reason: "too_young"},
		"truncated":   {Available: true, Truncated: true},
		"blocked":     {Available: true, Blocked: []string{"/usr"}},
	} {
		// A nil client would panic if the request were sent.
		if code := runLockdownApply(nil, "cli", "web", s, false, false, outputFlags{}, &stdout, &stderr); code == exitOK {
			t.Errorf("%s: exit = %d", name, code)
		}
	}
}
