package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestHelpGuides(t *testing.T) {
	want := map[string]string{"scripting": "--no-input", "exit-codes": "10  update", "environment": "LEVELRAIL_TOKEN"}
	for _, g := range helpGuides {
		if isKnownVerb(g.name) {
			t.Errorf("guide %q hides a command", g.name)
		}
		var out, errb bytes.Buffer
		if code := run("lr", []string{"help", g.name}, &out, &errb, envMap()); code != exitOK || !strings.Contains(out.String(), want[g.name]) {
			t.Errorf("help %s: code=%d output=%q", g.name, code, out.String())
		}
		if !strings.Contains(helpTopicList("lr"), "help "+g.name) {
			t.Errorf("topic list lacks %q", g.name)
		}
	}
}
