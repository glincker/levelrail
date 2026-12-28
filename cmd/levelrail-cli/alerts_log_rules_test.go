package main

import "testing"

// A flag name shared with the global output flags panics at parse time.
func TestLogRuleCommands_FlagsDoNotClash(t *testing.T) {
	for _, sub := range []string{"create", "preview"} {
		if code, _, stderr := runCLI("alerts", "log-rules", sub, "--help"); code != exitOK {
			t.Fatalf("%s --help exit %d: %s", sub, code, stderr)
		}
	}
}
