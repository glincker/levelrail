//go:build windows

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompletionInstallDefaultsToPowerShell(t *testing.T) {
	home := t.TempDir()
	setTestHome(t, home)
	var out, errb bytes.Buffer
	code := runCompletionInstall("levelrail-cli", nil, &out, &errb, func(string) (string, bool) { return "", false })
	if code != exitOK {
		t.Fatalf("code=%d stderr=%q", code, errb.String())
	}
	script := filepath.Join(home, ".config", "levelrail-cli", "completions", "levelrail-cli.ps1")
	if _, err := os.Stat(script); err != nil {
		t.Fatalf("%v; output %q", err, out.String())
	}
	if want := "$PROFILE:\n  . '" + script + "'"; !strings.Contains(out.String(), want) {
		t.Errorf("output lacks %q: %q", want, out.String())
	}
}
