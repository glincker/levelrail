package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompletionInstallBashRCPerOS(t *testing.T) {
	for goos, rc := range map[string]string{"darwin": "~/.bash_profile:", "linux": "~/.bashrc:"} {
		t.Run(goos, func(t *testing.T) {
			setTestHome(t, t.TempDir())
			var out, errb bytes.Buffer
			code := completionInstallFor(goos, "levelrail-cli", []string{"--shell", "bash"}, &out, &errb,
				func(string) (string, bool) { return "", false })
			if code != exitOK {
				t.Fatalf("code=%d stderr=%q", code, errb.String())
			}
			if !strings.Contains(out.String(), rc) {
				t.Errorf("output lacks %q: %q", rc, out.String())
			}
		})
	}
}

func TestZshCompletionSourcedWithoutCompinit(t *testing.T) {
	zshPath, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh not found on PATH")
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "levelrail-cli.zsh")
	if err := os.WriteFile(file, []byte(zshCompletionScript("levelrail-cli")), 0o600); err != nil {
		t.Fatal(err)
	}
	// -f skips rc files, so compdef is missing, as on a fresh Mac.
	cmd := exec.Command(zshPath, "-f", "-c", `source "$1" && print -r -- "${_comps[levelrail-cli]}"`, "zsh", file) //nolint:gosec // zshPath comes from exec.LookPath
	cmd.Env = append(os.Environ(), "HOME="+dir, "ZDOTDIR="+dir)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("source failed: %v\n%s", err, stderr.String())
	}
	if got := strings.TrimSpace(stdout.String()); got != "_levelrail_cli" {
		t.Errorf("registered %q, stderr %q", got, stderr.String())
	}
}
