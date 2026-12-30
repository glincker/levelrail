package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun_WriteCommandsHonorJSON(t *testing.T) {
	const secretValue = "s3cr3t-value-never-printed"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "/usage"):
			_, _ = w.Write([]byte(`[{"key":"TOKEN","apps":["web"],"hidden_apps":0}]`))
		case strings.HasSuffix(r.URL.Path, "/apps/web"):
			_, _ = w.Write([]byte(`{"name":"web","env":{"A":"1"}}`))
		case strings.HasSuffix(r.URL.Path, "/secrets"), strings.HasSuffix(r.URL.Path, "/secret-rotation"):
			_, _ = w.Write([]byte(`[]`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()

	valueFile := filepath.Join(t.TempDir(), "value")
	if err := os.WriteFile(valueFile, []byte(secretValue), 0o600); err != nil {
		t.Fatal(err)
	}

	cases := map[string][]string{
		"secrets expiry":    {"apps", "secrets", "expiry", "web", "TOKEN", "--clear"},
		"rotation set":      {"apps", "secrets", "rotation", "set", "web", "TOKEN", "--interval-days", "30"},
		"rotation rotate":   {"apps", "secrets", "rotation", "rotate", "web", "TOKEN", "--yes"},
		"rotation replace":  {"apps", "secrets", "rotation", "replace", "web", "TOKEN", "--value-file", valueFile, "--yes"},
		"shared env set":    {"shared-env", "set", "--scope", "project", "--id", "p1", "TOKEN", secretValue, "--secret"},
		"shared env delete": {"shared-env", "delete", "--scope", "project", "--id", "p1", "TOKEN", "--secret"},
		"shared env rotate": {"shared-env", "rotate", "--scope", "project", "--id", "p1", "TOKEN", "--value", secretValue},
		"apps env export":   {"apps", "env", "export", "web"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			stdout, stderr := runCLIExpectOK(t, append(args, "--json", "--api-url", srv.URL))
			var got map[string]any
			if err := json.Unmarshal([]byte(stdout), &got); err != nil {
				t.Fatalf("stdout is not one JSON object: %v (%q)", err, stdout)
			}
			if strings.Contains(stdout+stderr, secretValue) {
				t.Errorf("output holds the secret value: stdout=%q stderr=%q", stdout, stderr)
			}
		})
	}
}
