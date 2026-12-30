package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDomainsClientCertSet_KeyFileIsNeverSent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(path, []byte("-----BEGIN PRIVATE KEY-----\nc2VjcmV0\n-----END PRIVATE KEY-----\n"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	var stdout, stderr bytes.Buffer
	code := runDomainsClientCert("levelrail-cli", []string{"set", "web", "app.example.com", "--ca-file", path, "--api-url", "http://127.0.0.1:1", "--token", "t"}, &stdout, &stderr, func(string) (string, bool) { return "", false })
	out := stdout.String() + stderr.String()
	if code == exitOK || !strings.Contains(out, "private key") || strings.Contains(out, "c2VjcmV0") {
		t.Fatalf("code = %d, output = %q", code, out)
	}
}
