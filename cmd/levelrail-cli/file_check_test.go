package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun_FileCheck(t *testing.T) {
	watched := filepath.Join(t.TempDir(), "watched")
	if err := os.WriteFile(watched, []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"APP_FILE_CHECK_PATHS": watched, envFileCheckBaseline: filepath.Join(t.TempDir(), "b.json")}
	lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok }
	call := func(verb string) (int, string) {
		var out, errOut bytes.Buffer
		code := runFileCheck("cli", []string{verb}, &out, &errOut, lookup)
		return code, out.String() + errOut.String()
	}
	if code, out := call("compare"); code != exitValidation || !strings.Contains(out, "file-check baseline") {
		t.Fatalf("compare without baseline: %d %q", code, out)
	}
	if code, out := call("baseline"); code != exitOK {
		t.Fatalf("baseline: %d %q", code, out)
	}
	if code, out := call("compare"); code != exitOK {
		t.Fatalf("clean compare: %d %q", code, out)
	}
	if err := os.WriteFile(watched, []byte("b"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out := call("compare"); code != exitCheckFailed || !strings.Contains(out, "changed") {
		t.Fatalf("changed compare: %d %q", code, out)
	}
}
