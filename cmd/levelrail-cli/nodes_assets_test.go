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

func TestRun_NodesAssetsImportPrintsEveryLineError(t *testing.T) {
	var sent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		sent = string(b)
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"imported":0,"errors":["line 2: dates must be YYYY-MM-DD","line 3: no such server or device"]}`))
	}))
	defer srv.Close()
	file := filepath.Join(t.TempDir(), "assets.csv")
	if err := os.WriteFile(file, []byte("kind,id\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"nodes", "assets", "import", file, "--api-url", srv.URL}, &stdout, &stderr, envMap())

	if got != exitValidation {
		t.Fatalf("exit = %d, want %d (stderr=%q)", got, exitValidation, stderr.String())
	}
	if sent != "kind,id\n" {
		t.Errorf("sent = %q, want the file as is", sent)
	}
	for _, line := range []string{"line 2:", "line 3:"} {
		if !strings.Contains(stderr.String(), line) {
			t.Errorf("stderr = %q, want %q", stderr.String(), line)
		}
	}
}
