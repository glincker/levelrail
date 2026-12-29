package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// exampleLines returns the command lines of the Examples block.
func exampleLines(help string) []string {
	_, rest, ok := strings.Cut(help, "\nExamples:\n")
	if !ok {
		return nil
	}
	block, _, _ := strings.Cut(rest, "\n\n")
	return strings.Split(strings.TrimRight(block, "\n"), "\n")
}

// A flag parser stops at the first unknown flag, so the trailing probe is only reported when every example flag exists.
func TestHelpExamplesUseRegisteredFlags(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("HOME", t.TempDir())
	for _, dir := range []string{"my-app", "dist"} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	usages := map[string]func(string) string{
		"apps logs": appsLogsUsage, "logs": logsUsage, "apps deploy": appsDeployUsage, "deploy": deployUploadUsage,
		"apps env": appsEnvUsage, "env": envUsage, "open": openUsage,
	}
	for name, usage := range usages {
		help := usage(canonicalProg)
		lines := exampleLines(help)
		if len(lines) < 2 || len(lines) > 3 || firstExample(help) == "" {
			t.Errorf("%s: want two or three examples, got %q", name, lines)
		}
		if i := strings.Index(help, "\nFlags:"); i >= 0 && i < strings.Index(help, "\nExamples:") {
			t.Errorf("%s: examples must be above the flags", name)
		}
		for _, line := range lines {
			args := append(strings.Fields(line)[1:], "--zz-probe")
			var out, errb bytes.Buffer
			run(canonicalProg, args, &out, &errb, envMap())
			if !strings.Contains(out.String()+errb.String(), "zz-probe") {
				t.Errorf("%s: %q has a flag that is not registered: %s", name, line, errb.String())
			}
		}
	}
}
