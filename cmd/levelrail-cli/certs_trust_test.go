package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCertsTrustAddDryRun(t *testing.T) {
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		_, _ = io.WriteString(w, `{"anchor":{"name":"Lab","subject":"CN=Lab"},"dry_run":true,"warnings":["this CA can sign any name"]}`)
	}))
	defer srv.Close()
	file := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(file, []byte("PEM"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	env := func(string) (string, bool) { return "", false }
	code := runCerts("cli", []string{"trust", "add", "--file", file, "--dry-run", "--api-url", srv.URL, "--token", "t"}, &out, &errOut, env)
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if !strings.Contains(body, `"dry_run":true`) || !strings.Contains(out.String(), "not saved") || !strings.Contains(out.String(), "can sign any name") {
		t.Fatalf("body %q, out %q", body, out.String())
	}
}
