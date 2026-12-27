package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckRepo(t *testing.T) {
	dir := t.TempDir()
	noEnv := func(string) (string, bool) { return "", false }
	var out, errOut bytes.Buffer
	if code := runCheck("lr", []string{dir}, &out, &errOut, noEnv); code != exitValidation {
		t.Fatalf("empty dir exit %d", code)
	}
	if err := os.WriteFile(filepath.Join(dir, "app.yaml"), []byte("version: 1\nnope: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := runCheck("lr", []string{dir, "--format", "github"}, &out, &errOut, noEnv); code != exitCheckFailed {
		t.Fatalf("broken spec exit %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "::error file=app.yaml::") {
		t.Errorf("output: %s", out.String())
	}
}
