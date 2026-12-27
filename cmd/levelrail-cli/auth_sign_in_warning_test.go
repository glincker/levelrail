package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_AuthSignInCodeWarningAndDeny(t *testing.T) {
	const list = `{"codes":[{"id":"lc_1","requester_ip":"203.0.113.7","user_agent":"Firefox","created_at":"2026-10-10T10:00:00Z","expires_at":"2026-10-10T10:10:00Z","revealable":true}],"approvals":[]}`
	const revealed = `{"code":"ABCD-EF12","requester_ip":"203.0.113.7","user_agent":"Firefox","created_at":"2026-10-10T10:00:00Z","expires_at":"2026-10-10T10:10:00Z"}`
	const warning = "Never read this code to anyone. No one will ask for it."
	routes := map[string]string{
		"GET /api/v1/auth/sign-in-requests":                    list,
		"POST /api/v1/auth/sign-in-requests/codes/lc_1/reveal": revealed,
		"POST /api/v1/auth/sign-in-requests/codes/lc_1/deny":   "",
	}
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{"code", []string{"auth", "code"}, []string{"ABCD-EF12", "203.0.113.7", "Firefox", warning, "auth deny lc_1"}},
		{"reveal", []string{"auth", "sign-in-requests", "reveal", "lc_1"}, []string{"ABCD-EF12", "203.0.113.7", "Firefox", warning, "auth deny lc_1"}},
		{"deny a code", []string{"auth", "deny", "lc_1"}, []string{"denied sign-in lc_1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, ok := routes[r.Method+" "+r.URL.Path]
				if !ok {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
					return
				}
				if body == "" {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(body))
			}))
			defer srv.Close()
			var stdout, stderr bytes.Buffer
			args := append(tt.args, "--token", "tok", "--api-url", srv.URL)
			if got := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); got != exitOK {
				t.Fatalf("exit = %d (stderr=%q)", got, stderr.String())
			}
			all := stdout.String() + stderr.String()
			for _, w := range tt.want {
				if !strings.Contains(all, w) {
					t.Errorf("output = %q, want %q", all, w)
				}
			}
		})
	}
}
