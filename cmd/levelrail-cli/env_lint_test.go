package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func lintRun(args ...string) (string, int) {
	var out, errb bytes.Buffer
	code := run("levelrail-cli-test", append([]string{"env", "lint"}, args...), &out, &errb, envMap())
	return out.String() + errb.String(), code
}

func TestEnvLintFlagsBadKeyAndSecretShape(t *testing.T) {
	// Built at runtime so repo scanners see no credential literal.
	secret := "AKIA" + "IOSFODNN7EXAMPLE"
	file := filepath.Join(t.TempDir(), "sample.vars")
	body := "a b=1\nTOKEN=" + secret + "\nOK=fine\nOK=second\n"
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	out, code := lintRun(file)
	if code != exitCheckFailed {
		t.Fatalf("exit = %d, out=%q", code, out)
	}
	for _, want := range []string{"TOKEN", "OK is set again"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %q", want, out)
		}
	}
	if strings.Contains(out, secret) || strings.Contains(out, "second") || strings.Contains(out, "fine") {
		t.Errorf("value echoed: %q", out)
	}
}

func TestEnvLintCleanAndUnreadable(t *testing.T) {
	file := filepath.Join(t.TempDir(), "sample.vars")
	if err := os.WriteFile(file, []byte("PORT=3000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, code := lintRun(file); code != exitOK || !strings.Contains(out, "clean") {
		t.Fatalf("code=%d out=%q", code, out)
	}
	if _, code := lintRun(filepath.Join(t.TempDir(), "missing")); code != exitValidation {
		t.Fatalf("code = %d", code)
	}
}

func TestEnvLintJSONFlag(t *testing.T) {
	file := filepath.Join(t.TempDir(), "sample.vars")
	if err := os.WriteFile(file, []byte("OK=1\nOK=2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"--json", file}, {file, "--json"}, {"--format", "github", file, "--json"}} {
		out, code := lintRun(args...)
		var got []envLintResult
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("%v: not JSON: %v: %q", args, err, out)
		}
		if code != exitCheckFailed || len(got) != 1 || got[0].File != file || len(got[0].Findings) != 1 || got[0].Findings[0].Code != "duplicate_key" {
			t.Fatalf("%v: code=%d got=%+v", args, code, got)
		}
	}
	if out, code := lintRun(file, "--nope"); code != exitUsage || !strings.Contains(out, "-nope") {
		t.Fatalf("code=%d out=%q", code, out)
	}
}
