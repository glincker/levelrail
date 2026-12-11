package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBucketsDeleteReportsRealState(t *testing.T) {
	tests := []struct {
		name, body, want string
		status           int
	}{
		{"pending", `{"state":"deleting"}`, `"deleted": false`, http.StatusAccepted},
		{"removed", "", `"deleted": true`, http.StatusNoContent},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()
			var stdout, stderr bytes.Buffer
			env := func(string) (string, bool) { return "", false }
			args := []string{"storage", "buckets", "delete", "sb_b", "--json", "--api-url", srv.URL, "--token", "t"}
			if code := run("lr", args, &stdout, &stderr, env); code != exitOK || !strings.Contains(stdout.String(), tt.want) {
				t.Fatalf("exit = %d stdout = %s stderr = %s", code, stdout.String(), stderr.String())
			}
		})
	}
}
