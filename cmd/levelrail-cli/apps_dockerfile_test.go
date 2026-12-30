package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestAppsDockerfilePrintJSON(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run("levelrail-cli", []string{"apps", "dockerfile", dir, "--print", "--json"}, &stdout, &stderr, func(string) (string, bool) { return "", false })
	if code != exitOK {
		t.Fatalf("exit %d, stderr %s", code, stderr.String())
	}
	var res dockerfileResult
	if err := json.Unmarshal(stdout.Bytes(), &res); err != nil {
		t.Fatalf("stdout is not JSON: %v: %s", err, stdout.String())
	}
	if res.Dockerfile == "" || len(res.Written) != 0 {
		t.Fatalf("result = %+v", res)
	}
	if _, err := os.Lstat(filepath.Join(dir, "Dockerfile")); !os.IsNotExist(err) {
		t.Fatalf("--print wrote a file: %v", err)
	}
}
