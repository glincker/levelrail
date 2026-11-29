package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnvCheckExitCodes(t *testing.T) {
	dir := t.TempDir()
	example := filepath.Join(dir, ".env.example")
	if err := os.WriteFile(example, []byte("DATABASE_URL=postgres://x\nPORT=3000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	bodies := map[string][]byte{}
	srv := routeServer(t, map[string]any{
		"POST /api/v1/apps/web/env/contract/check": map[string]any{"mode": "warn", "violations": []map[string]string{{"key": "DATABASE_URL", "kind": "missing", "reason": "required key is not set"}}},
	}, bodies)
	var out, errb bytes.Buffer
	code := run("levelrail-cli-test", cliArgs(srv, "env", "check", "web", "--file", example, "--format", "github"), &out, &errb, envMap())
	if code != exitCheckFailed {
		t.Fatalf("exit = %d, want %d (stderr=%q)", code, exitCheckFailed, errb.String())
	}
	if !strings.Contains(out.String(), "::error file=") || !strings.Contains(out.String(), "DATABASE_URL missing") {
		t.Errorf("annotation missing: %q", out.String())
	}
	body := string(bodies["POST /api/v1/apps/web/env/contract/check"])
	if !strings.Contains(body, "DATABASE_URL") || strings.Contains(body, "postgres://") {
		t.Errorf("request must carry names only: %q", body)
	}
}

func TestEnvCheckCleanAndBadFile(t *testing.T) {
	srv := routeServer(t, map[string]any{
		"POST /api/v1/apps/web/env/contract/check": map[string]any{"mode": "warn", "violations": []map[string]string{}},
	}, map[string][]byte{})
	out, _ := runCLIExpectOK(t, cliArgs(srv, "env", "check", "web"))
	if !strings.Contains(out, "env contract met") {
		t.Errorf("out = %q", out)
	}
	runCLIExpectValidationError(t, cliArgs(srv, "env", "check", "web", "--file", filepath.Join(t.TempDir(), "missing")))
}

func TestParseEnvSchemaKeys(t *testing.T) {
	keys, err := parseEnvSchemaKeys([]byte(`{"properties":{"A":{},"B":{}},"required":["A"]}`))
	if err != nil || len(keys) != 2 || keys[0].Optional || !keys[1].Optional {
		t.Fatalf("keys = %+v err = %v", keys, err)
	}
}
