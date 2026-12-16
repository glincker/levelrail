package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEnvironmentsEnvCopySendsKeysAndDryRun(t *testing.T) {
	var path, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		path, body = r.URL.Path, string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"from_environment_id":"e1","environment_id":"e2","dry_run":true,"results":[{"key":"A","action":"add","secret":true}]}`))
	}))
	defer srv.Close()
	code, out, _ := runIaC([]string{"environments", "env", "copy", "e2", "--from", "e1", "--key", "A", "--key", "B", "--overwrite", "--dry-run", "--token", "t", "--api-url", srv.URL}, nil)
	if code != exitOK || !strings.Contains(out, "add") {
		t.Fatalf("code = %d, out = %q", code, out)
	}
	if path != "/api/v1/environments/e2/env/copy" {
		t.Fatalf("path = %q", path)
	}
	for _, want := range []string{`"from_environment_id":"e1"`, `"keys":["A","B"]`, `"overwrite":true`, `"dry_run":true`} {
		if !strings.Contains(body, want) {
			t.Errorf("body %s lacks %s", body, want)
		}
	}
	if code, _, _ := runIaC([]string{"environments", "env", "copy", "e2", "--token", "t", "--api-url", srv.URL}, nil); code == exitOK {
		t.Fatal("missing --from and --key must fail")
	}
}
