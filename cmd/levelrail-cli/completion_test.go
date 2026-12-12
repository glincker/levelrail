package main

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/clitree"
)

func TestRunCompletion_Dispatch(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantExit   int
		wantStdout string
		wantStderr string
	}{
		{name: "no shell", args: nil, wantExit: exitUsage, wantStderr: "Usage:"},
		{name: "help", args: []string{"-h"}, wantExit: exitOK, wantStdout: "Usage:"},
		{name: "bash", args: []string{"bash"}, wantExit: exitOK, wantStdout: "complete -F"},
		{name: "zsh", args: []string{"zsh"}, wantExit: exitOK, wantStdout: "#compdef"},
		{name: "fish", args: []string{"fish"}, wantExit: exitOK, wantStdout: "complete -c"},
		{name: "powershell", args: []string{"powershell"}, wantExit: exitOK, wantStdout: "Register-ArgumentCompleter"},
		{name: "unknown shell", args: []string{"nushell"}, wantExit: exitUsage, wantStderr: "unknown completion shell"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			got := runCompletion("levelrail-cli-test", tt.args, &stdout, &stderr, envMap())
			if got != tt.wantExit {
				t.Errorf("exit = %d, want %d (stdout=%q stderr=%q)", got, tt.wantExit, stdout.String(), stderr.String())
			}
			if tt.wantStdout != "" && !strings.Contains(stdout.String(), tt.wantStdout) {
				t.Errorf("stdout = %q, want it to contain %q", stdout.String(), tt.wantStdout)
			}
			if tt.wantStderr != "" && !strings.Contains(stderr.String(), tt.wantStderr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr.String(), tt.wantStderr)
			}
		})
	}
}

// TestBashCompletionScript_ValidSyntax runs the generated bash script
// through "bash -n" (parse-only, no execution) so a syntax mistake in the
// generator is caught by "go test" instead of by a user's shell.
func TestBashCompletionScript_ValidSyntax(t *testing.T) {
	bashPath, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not found on PATH")
	}

	script := bashCompletionScript("levelrail-cli")
	cmd := exec.Command(bashPath, "-n") //nolint:gosec // bashPath comes from exec.LookPath("bash"), not user input
	cmd.Stdin = strings.NewReader(script)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("bash -n rejected generated script: %v\n%s\n---\n%s", err, stderr.String(), script)
	}
}

func TestFishCompletionScript_ValidSyntax(t *testing.T) {
	fishPath, err := exec.LookPath("fish")
	if err != nil {
		t.Skip("fish not found on PATH")
	}

	script := fishCompletionScript("levelrail-cli")
	cmd := exec.Command(fishPath, "--no-execute", "-c", script) //nolint:gosec // fishPath comes from exec.LookPath("fish"), not user input
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("fish --no-execute rejected generated script: %v\n%s\n---\n%s", err, stderr.String(), script)
	}
}

func TestZshCompletionScript_ValidSyntax(t *testing.T) {
	zshPath, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh not found on PATH")
	}

	script := zshCompletionScript("levelrail-cli")
	cmd := exec.Command(zshPath, "-n") //nolint:gosec // zshPath comes from exec.LookPath("zsh"), not user input
	cmd.Stdin = strings.NewReader(script)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("zsh -n rejected generated script: %v\n%s\n---\n%s", err, stderr.String(), script)
	}
}

func TestCompletionScripts_CoverKnownVerbs(t *testing.T) {
	for _, gen := range []struct {
		name   string
		render func(string) string
	}{
		{"bash", bashCompletionScript},
		{"zsh", zshCompletionScript},
		{"fish", fishCompletionScript},
	} {
		script := gen.render("levelrail-cli")
		for _, want := range []string{"apps", "log-drain", "organizations", "webhook-deliveries", "migrate", "coolify"} {
			if !strings.Contains(script, want) {
				t.Errorf("%s script missing verb %q", gen.name, want)
			}
		}
	}
}

func TestSanitizeIdent(t *testing.T) {
	tests := map[string]string{
		"levelrail-cli": "levelrail_cli",
		"lr":            "lr",
		"":              "_",
		"9lr":           "_9lr",
	}
	for in, want := range tests {
		if got := sanitizeIdent(in); got != want {
			t.Errorf("sanitizeIdent(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestCommandTree_MatchesDispatchSwitches fails when cliCommandTree drifts from the switch cases, since completion depends on it.
func TestCommandTree_MatchesDispatchSwitches(t *testing.T) {
	dispatched := extractDispatchedVerbs(t)

	tree := map[string]bool{}
	for _, e := range walkFullCommandTree() {
		for _, c := range e.children {
			tree[c] = true
		}
	}

	for name := range dispatched {
		if !tree[name] {
			t.Errorf("command %q is dispatched in source (switch args[0]) but missing from clitree.Tree: add `%q: nil,` (or its Subs) to internal/clitree/tree.go, nothing else lists it. Then run: go test ./cmd/levelrail-cli -run TestCommandTree_MatchesDispatchSwitches", name, name)
		}
	}
	for name := range tree {
		if !dispatched[name] {
			t.Errorf("command %q is listed in cliCommandTree but no dispatch switch in source has a matching case anymore. Fix: remove it from internal/clitree/tree.go, then run: go test ./cmd/levelrail-cli -run TestCommandTree_MatchesDispatchSwitches", name)
		}
	}
}

// extractDispatchedVerbs reads the generated verb list; the regen check keeps it fresh against the sources.
func extractDispatchedVerbs(t *testing.T) map[string]bool {
	t.Helper()
	found := make(map[string]bool, len(clitree.DispatchedVerbs))
	for _, v := range clitree.DispatchedVerbs {
		found[v] = true
	}
	return found
}

// Per-verb flags must reach every shell script, not only the global ones.
func TestCompletionScripts_CarryPerVerbFlags(t *testing.T) {
	for name, gen := range map[string]func(string) string{
		"bash": bashCompletionScript, "zsh": zshCompletionScript, "fish": fishCompletionScript, "powershell": powershellCompletionScript,
	} {
		script := gen("levelrail-cli")
		for _, want := range []string{"apps deploy", "--image", "--dockerfile-file"} {
			if !strings.Contains(script, want) {
				t.Errorf("%s script lacks %q", name, want)
			}
		}
	}
	if flags := verbFlagTable()["apps deploy"]; len(flags) == 0 {
		t.Fatal("apps deploy has no flags in the table")
	}
}
