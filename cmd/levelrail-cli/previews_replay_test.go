package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAppsPreviewsReplayVerdictAndExitCode(t *testing.T) {
	tests := []struct {
		name, body, want string
		code             int
	}{
		{"same", `{"items":[],"differs":0,"verdict":"same","counts":{"replayed":2,"eligible":3}}`, "same: 2 replayed, 0 differ, of 3 eligible", exitOK},
		{"different", `{"items":[{"method":"GET","path":"/a","differs":true,"reasons":["shape"],"shape_removed":["$.id:number"]}],"differs":1,"verdict":"different","counts":{"replayed":1,"differs":1,"eligible":1}}`, "GET /a - $.id:number", exitCheckFailed},
		{"inconclusive", `{"items":[],"differs":0,"verdict":"inconclusive","counts":{}}`, "inconclusive: 0 replayed, 0 differ, of 0 eligible", exitCheckFailed},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			var stdout, stderr bytes.Buffer
			code := run("levelrail-cli-test", []string{"apps", "previews", "replay", "web", "7", "--api-url", srv.URL},
				&stdout, &stderr, func(string) (string, bool) { return "", false })
			if code != tc.code || !strings.Contains(stdout.String(), tc.want) {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
			}
		})
	}
}
