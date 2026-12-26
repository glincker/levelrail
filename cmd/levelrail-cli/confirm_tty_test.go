package main

import (
	"io"
	"strings"
	"testing"
)

func TestConfirmOnTerminal_NonTerminalDoesNotBlockScripts(t *testing.T) {
	if err := confirmOnTerminal(strings.NewReader("n\n"), io.Discard, "Delete x", false); err != nil {
		t.Fatalf("non-terminal run = %v, want nil", err)
	}
}
