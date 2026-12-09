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
