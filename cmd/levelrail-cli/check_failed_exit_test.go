package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRun_FailedCheckExitsNonZero(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		fail, pass string
	}{
		{"monitors test", []string{"monitors", "test", "https://example.com"}, `{"ok":false}`, `{"ok":true}`},
		{"alerts test failed", []string{"alerts", "test", "web", "r1"}, `{"outcome":"failed"}`, `{"outcome":"delivered"}`},
		{"alerts test no channel", []string{"alerts", "test", "web", "r1"}, `{"outcome":"no_channel"}`, `{"outcome":"delivered"}`},
		{"status webhook ping", []string{"status-page", "webhooks", "test", "h1"}, `{"delivered":false}`, `{"delivered":true}`},
		{"dns-connect test", []string{"domains", "dns-connect", "test", "--provider", "hetzner"}, `{"ok":false}`, `{"ok":true}`},
		{"clusters test", []string{"clusters", "test", "c1"}, `{"ok":false}`, `{"ok":true}`},
		{"endpoint unreachable", []string{"models", "endpoint", "test", "ep"}, `{"state":"unreachable"}`, `{"state":"online"}`},
		{"endpoint auth failed", []string{"models", "endpoint", "test", "ep"}, `{"state":"auth_failed"}`, `{"state":"slow"}`},
		{"endpoint error", []string{"models", "endpoint", "test", "ep"}, `{"state":"error"}`, `{"state":"online"}`},
		{"ai provider test", []string{"settings", "ai-assistant", "providers", "test", "openai"}, `{"ok":false}`, `{"ok":true}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for _, c := range []struct {
				body string
				want int
			}{{tc.fail, exitCheckFailed}, {tc.pass, exitOK}} {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, c.body)
				}))
				for _, extra := range [][]string{nil, {"--json"}} {
					args := append(append(append([]string{}, tc.args...), "--api-url", srv.URL), extra...)
					var out, errOut bytes.Buffer
					if code := run("levelrail-cli-test", args, &out, &errOut, envMap()); code != c.want {
						t.Errorf("%s %v: exit = %d, want %d (stdout=%q stderr=%q)", c.body, extra, code, c.want, out.String(), errOut.String())
					}
				}
				srv.Close()
			}
		})
	}
}
