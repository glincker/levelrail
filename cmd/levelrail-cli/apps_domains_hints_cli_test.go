package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const domainAddWithHints = `{"app":"web","domains":["example.com"],"changed":true,"hints":[{"domain":"example.com","dns":{"status":"missing","expected":["203.0.113.10"],"record":{"type":"A","name":"example.com","value":"203.0.113.10"}},"port":{"port":8080,"source":"image EXPOSE","saved":3000,"matches":false}}]}`
const domainAddNoHints = `{"app":"web","domains":["example.com"],"changed":true}`

func runDomainAdd(t *testing.T, cmd []string, body string, extra ...string) (string, int) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPatch {
			_, _ = w.Write([]byte(body))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	var stdout, stderr bytes.Buffer
	env := func(string) (string, bool) { return "", false }
	args := append(append(append([]string{}, cmd...), "web", "example.com", "--api-url", srv.URL, "--token", "t"), extra...)
	code := run("lr", args, &stdout, &stderr, env)
	return stdout.String(), code
}

func TestDomainAddPrintsHints(t *testing.T) {
	paths := map[string][]string{
		"apps domains add": {"apps", "domains", "add"},
		"domains add":      {"domains", "add"},
	}
	for name, cmd := range paths {
		t.Run(name, func(t *testing.T) {
			out, code := runDomainAdd(t, cmd, domainAddWithHints)
			if code != exitOK {
				t.Fatalf("exit = %d, out = %s", code, out)
			}
			if !strings.Contains(out, "Add record: A example.com -> 203.0.113.10") || !strings.Contains(out, "Port: suggest 8080 (image EXPOSE)") {
				t.Fatalf("hint lines missing: %s", out)
			}
			out, _ = runDomainAdd(t, cmd, domainAddNoHints)
			if strings.Contains(out, "DNS:") || strings.Contains(out, "Port:") {
				t.Fatalf("unexpected hint lines: %s", out)
			}
			out, code = runDomainAdd(t, cmd, domainAddWithHints, "--json")
			var got struct {
				Hints []map[string]any `json:"hints"`
			}
			if code != exitOK || json.Unmarshal([]byte(out), &got) != nil || len(got.Hints) != 1 {
				t.Fatalf("json hints = %s", out)
			}
		})
	}
}
