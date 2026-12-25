package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_LongDataCommandsWait(t *testing.T) {
	for name, tc := range map[string]struct {
		args   []string
		status string
		want   int
	}{
		"compose backup":   {[]string{"apps", "backups", "run", "shop", "db", "--target", "t"}, "succeeded", exitOK},
		"database copy":    {[]string{"backups", "restore-as-new", "main", "--backup", "b", "--new-name", "copy"}, "failed", exitDeployFailed},
		"volume copy":      {[]string{"app-volume-backups", "restore-as-new", "web", "data", "--backup", "b"}, "succeeded", exitOK},
		"database upgrade": {[]string{"databases", "major-upgrade", "main", "--version", "17", "--confirm", "main"}, "failed", exitDeployFailed},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == http.MethodPost {
					w.WriteHeader(http.StatusAccepted)
					_, _ = io.WriteString(w, `{"id":"op1","status":"running"}`)
					return
				}
				_, _ = io.WriteString(w, `[{"id":"other","status":"running"},{"id":"op1","status":"`+tc.status+`"}]`)
			}))
			defer srv.Close()
			var stdout, stderr bytes.Buffer
			got := run("levelrail", append(tc.args, "--wait", "--api-url", srv.URL), &stdout, &stderr, envMap())
			if got != tc.want || !strings.Contains(stdout.String(), `"op1": `+tc.status) {
				t.Fatalf("exit = %d, want %d; stdout %q stderr %q", got, tc.want, stdout.String(), stderr.String())
			}
		})
	}
}
