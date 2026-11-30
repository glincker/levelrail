package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestHelpWords_Search(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run("lr", []string{"help", "roll", "back"}, &out, &errb, envMap()); code != exitOK {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out.String(), "rollback") {
		t.Errorf("search output = %q", out.String())
	}
	out.Reset()
	if code := run("lr", []string{"help", "setup"}, &out, &errb, envMap()); code != exitOK {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out.String(), "setup status") {
		t.Errorf("known verb must print its own help, got %q", out.String())
	}
}
