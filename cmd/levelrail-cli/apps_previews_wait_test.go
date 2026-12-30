package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAppsPreviewsWait(t *testing.T) {
	old := waitPollInterval
	waitPollInterval = time.Millisecond
	defer func() { waitPollInterval = old }()

	cases := []struct {
		name    string
		bodies  []string
		code    int
		wantURL string
	}{
		{"building then healthy", []string{`"status":"building","head_sha":"abc123"`, `"status":"active","head_sha":"abc123"`}, exitOK, "https://pr-7.example.test"},
		{"failed", []string{`"status":"failed","head_sha":"abc123"`}, exitDeployFailed, ""},
		{"stale head keeps waiting", []string{`"status":"failed","head_sha":"old999"`, `"status":"active","head_sha":"abc123"`}, exitOK, "https://pr-7.example.test"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v1/settings/ingress" {
					_, _ = w.Write([]byte(`{}`))
					return
				}
				body := tc.bodies[min(calls, len(tc.bodies)-1)]
				calls++
				_, _ = w.Write([]byte(`[{"pr_number":7,"domain":"pr-7.example.test",` + body + `}]`))
			}))
			defer srv.Close()
			var stdout, stderr bytes.Buffer
			code := run("levelrail-cli-test", []string{"apps", "previews", "wait", "web", "7", "--sha", "abc", "--api-url", srv.URL}, &stdout, &stderr, envMap())
			if code != tc.code || strings.TrimSpace(stdout.String()) != tc.wantURL {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
			}
		})
	}
}
