package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_AppsAttach_PendingAndApply(t *testing.T) {
	commands := map[string][]string{
		"connect":        {"apps", "connect", "web", "main"},
		"disconnect":     {"apps", "disconnect", "web", "DATABASE_URL"},
		"database set":   {"apps", "database", "set", "web", "--database-name", "main", "--env-var", "DATABASE_URL", "--field", "url"},
		"database clear": {"apps", "database", "clear", "web"},
	}
	for name, command := range commands {
		t.Run(name, func(t *testing.T) {
			restarted := false
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/restart") {
					restarted = true
				}
				_, _ = io.WriteString(w, `{}`)
			}))
			defer srv.Close()
			args := append(append([]string{}, command...), "--api-url", srv.URL)

			stdout, _ := runCLIExpectOK(t, args)
			if !strings.Contains(stdout, "pending: web picks it up on its next restart") || restarted {
				t.Errorf("stdout = %q, restarted = %v, want only the pending line", stdout, restarted)
			}

			stdout, _ = runCLIExpectOK(t, append(args, "--json"))
			if !strings.Contains(stdout, `"applied": false`) || strings.Contains(stdout, "pending:") {
				t.Errorf("json = %q, want applied false and no prose", stdout)
			}

			stdout, _ = runCLIExpectOK(t, append(args, "--apply"))
			if !restarted || strings.Contains(stdout, "pending:") {
				t.Errorf("stdout = %q, restarted = %v, want a restart", stdout, restarted)
			}
		})
	}
}

// newWriteEchoServer records only writes, so the reads behind the pending line do not overwrite them.
func newWriteEchoServer(t *testing.T) (srv *httptest.Server, gotPath, gotMethod *string) {
	t.Helper()
	gotPath, gotMethod = new(string), new(string)
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			*gotPath, *gotMethod = r.URL.Path, r.Method
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	return srv, gotPath, gotMethod
}
