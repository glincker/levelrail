package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/agentguide"
)

func TestAgentsGuide_NamesOnlyRealCommands(t *testing.T) {
	seen := 0
	for _, line := range strings.Split(agentguide.Render("levelrail-cli"), "\n") {
		if !strings.HasPrefix(line, "levelrail-cli ") {
			continue
		}
		seen++
		if err := resolveCommand(line, true); err != nil {
			t.Error(err)
		}
	}
	if seen == 0 {
		t.Fatal("guide names no command")
	}
}

func TestAgentsGuide_Prints(t *testing.T) {
	var out, errOut bytes.Buffer
	noEnv := func(string) (string, bool) { return "", false }
	if code := runAgents("lr", []string{"guide"}, &out, &errOut, noEnv); code != exitOK {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "lr apps wait <app>") || strings.Contains(out.String(), "{{") {
		t.Errorf("unexpected guide:\n%s", out.String())
	}
}
