package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestAppsBulkNothingToActOnExitCode(t *testing.T) {
	tests := []struct {
		status string
		want   int
	}{
		{"skipped", exitOK},
		{"denied", exitCheckFailed},
		{"not_found", exitCheckFailed},
	}
	for _, tt := range tests {
		t.Run(tt.status, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(apiclient.BulkAppsResponse{Results: []apiclient.BulkAppResult{{Name: "web", Status: tt.status}}})
			}))
			defer srv.Close()
			var stdout, stderr bytes.Buffer
			got := run("levelrail-cli-test", []string{"apps", "bulk", "restart", "--tag", "x", "--yes", "--api-url", srv.URL}, &stdout, &stderr, envMap())
			if got != tt.want {
				t.Fatalf("exit = %d, want %d (stderr=%q)", got, tt.want, stderr.String())
			}
		})
	}
}
