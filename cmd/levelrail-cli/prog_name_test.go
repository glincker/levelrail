package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestNormalizeProg(t *testing.T) {
	tests := []struct {
		name    string
		arg0    string
		windows bool
		want    string
	}{
		{"canonical", "levelrail-cli", false, "levelrail-cli"},
		{"short", "lrail", false, "lrail"},
		{"short exe windows", "lrail.exe", true, "lrail"},
		{"canonical exe windows", "levelrail-cli.exe", true, "levelrail-cli"},
		{"full path", "/usr/local/bin/lrail", false, "lrail"},
		{"windows path", `C:\Tools\lrail.exe`, true, "lrail"},
		{"mixed case windows", `C:\Tools\LRail.EXE`, true, "lrail"},
		{"mixed case unix is unknown", "LRail", false, "levelrail-cli"},
		{"renamed", "mytool", false, "levelrail-cli"},
		{"test binary", "levelrail-cli.test", false, "levelrail-cli"},
		{"go run temp", "/tmp/go-build123/b001/exe/levelrail-cli-x", false, "levelrail-cli"},
		{"empty", "", false, "levelrail-cli"},
		{"exe suffix unix is unknown", "lrail.exe", false, "levelrail-cli"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := normalizeProgFor(tt.arg0, tt.windows); got != tt.want {
				t.Errorf("normalizeProgFor(%q) = %q, want %q", tt.arg0, got, tt.want)
			}
		})
	}
}

func TestCompletion_BothNames(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish", "powershell"} {
		t.Run(shell, func(t *testing.T) {
			var long, short, errb bytes.Buffer
			if runCompletion("levelrail-cli", []string{shell}, &long, &errb, envMap()) != exitOK {
				t.Fatalf("long exit, stderr=%q", errb.String())
			}
			if runCompletion("lrail", []string{shell}, &short, &errb, envMap()) != exitOK {
				t.Fatalf("short exit, stderr=%q", errb.String())
			}
			if !strings.Contains(short.String(), "lrail") || strings.Contains(short.String(), "levelrail-cli") {
				t.Errorf("short script must reference only lrail")
			}
			if !strings.Contains(long.String(), "levelrail-cli") {
				t.Errorf("long script must reference levelrail-cli")
			}
		})
	}
}

func runUnder(prog string, args ...string) (string, string) {
	var out, errb bytes.Buffer
	run(prog, args, &out, &errb, func(string) (string, bool) { return "", false })
	return out.String(), errb.String()
}

func TestHelpAndUnknownUnderBothNames(t *testing.T) {
	longOut, _ := runUnder("levelrail-cli", "--help")
	shortOut, _ := runUnder("lrail", "--help")
	if longOut == "" || shortOut == "" {
		t.Fatalf("empty help")
	}
	if want := strings.ReplaceAll(longOut, "levelrail-cli", "lrail"); shortOut != want {
		t.Errorf("lrail help differs from canonical help beyond the program name")
	}
	_, longErr := runUnder("levelrail-cli", "nosuchcmd")
	_, shortErr := runUnder("lrail", "nosuchcmd")
	if !strings.Contains(shortErr, "lrail") || strings.Contains(shortErr, "levelrail-cli") {
		t.Errorf("unknown command under lrail should use lrail: %q", shortErr)
	}
	if want := strings.ReplaceAll(longErr, "levelrail-cli", "lrail"); shortErr != want {
		t.Errorf("unknown output differs beyond the name:\n%q\n%q", shortErr, want)
	}
	// Any other name collapses to the canonical program name in main, so output is the old one.
	if normalizeProg("renamed") != "levelrail-cli" {
		t.Errorf("fallback must be canonical")
	}
}

func TestDocsIdenticalUnderBothNames(t *testing.T) {
	longOut, _ := runUnder("levelrail-cli", "docs")
	shortOut, _ := runUnder("lrail", "docs")
	if longOut == "" {
		t.Fatalf("empty docs output")
	}
	if longOut != shortOut {
		t.Errorf("docs output must not depend on the invoked name")
	}
	if cliProg != "lrail" {
		t.Errorf("cliProg = %q after docs, want lrail restored", cliProg)
	}
}
