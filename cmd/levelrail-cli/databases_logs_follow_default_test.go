package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRun_DatabasesLogs_TerminalFollowsByDefault(t *testing.T) {
	prev := stdoutIsTerminal
	stdoutIsTerminal = func(io.Writer) bool { return true }
	t.Cleanup(func() { stdoutIsTerminal = prev })

	for _, tc := range []struct {
		name, want string
		args       []string
	}{
		{"bare", "/api/v1/databases/db/logs/stream", nil},
		{"no-follow", "/api/v1/databases/db/logs", []string{"--no-follow"}},
		{"search flag", "/api/v1/databases/db/logs", []string{"--since", "1h"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var gotPath string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath = r.URL.Path
				// A 404 ends the stream at once instead of reconnecting.
				w.WriteHeader(http.StatusNotFound)
			}))
			defer srv.Close()

			args := append([]string{"databases", "logs", "db", "--api-url", srv.URL}, tc.args...)
			runCLIExpectAPIError(t, args)
			if gotPath != tc.want {
				t.Errorf("path = %q, want %q", gotPath, tc.want)
			}
		})
	}
}
