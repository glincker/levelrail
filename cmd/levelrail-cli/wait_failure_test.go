package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWaitPrintsFailureReason(t *testing.T) {
	const backup = `{"id":"bk1","resource_kind":"database","database_name":"db","target_id":"t1","status":"failed","error":"boom: access denied","guidance":"Update the access key."}`
	const volume = `{"id":"bk1","resource_kind":"volume","service_name":"web","volume_name":"data","target_id":"t1","status":"failed","error":"boom: access denied","guidance":"Update the access key."}`
	const restore = `{"id":"r1","database_name":"db","status":"failed","error":"boom: access denied"}`

	for name, tc := range map[string]struct {
		row  string
		run  func(args []string, stdout, stderr io.Writer) int
		args []string
		want []string
	}{
		"backup": {backup, func(a []string, o, e io.Writer) int { return runBackupsTrigger("lr", a, o, e, envMap()) },
			[]string{"--target", "t1", "db"}, []string{"boom: access denied", "Update the access key.", "Retry: lr backups trigger db --target t1"}},
		"volume backup": {volume, func(a []string, o, e io.Writer) int { return runAppVolumeBackupsTrigger("lr", a, o, e, envMap()) },
			[]string{"--target", "t1", "web", "data"}, []string{"boom: access denied", "Retry: lr app-volume-backups trigger web data --target t1"}},
		"restore": {restore, func(a []string, o, e io.Writer) int {
			return runBackupsRestore("lr", a, o, e, envMap(), strings.NewReader(""))
		}, []string{"--backup", "bk1", "--confirm", "db", "db"}, []string{"boom: access denied"}},
		"pitr restore": {restore, func(a []string, o, e io.Writer) int {
			return runPITRRestore("lr", a, o, e, envMap(), strings.NewReader(""))
		}, []string{"--base-backup", "bk1", "--target-time", "2026-01-01T00:00:00Z", "--confirm", "db", "db"}, []string{"boom: access denied"}},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodPost {
				w.WriteHeader(http.StatusAccepted)
				_, _ = io.WriteString(w, strings.Replace(tc.row, `"failed"`, `"running"`, 1))
				return
			}
			_, _ = io.WriteString(w, "["+tc.row+"]")
		}))
		for _, jsonOut := range []bool{false, true} {
			args := []string{"--api-url", srv.URL, "--token", "x", "--wait"}
			if jsonOut {
				args = append(args, "--json")
			}
			var stdout, stderr bytes.Buffer
			if code := tc.run(append(args, tc.args...), &stdout, &stderr); code != exitDeployFailed {
				t.Errorf("%s: code = %d, stderr = %s", name, code, stderr.String())
			}
			out := stdout.String()
			if jsonOut {
				if !strings.HasPrefix(out, "{") || strings.Contains(out, "Retry:") {
					t.Errorf("%s: --json output changed: %q", name, out)
				}
				continue
			}
			for _, w := range tc.want {
				if !strings.Contains(out, w) {
					t.Errorf("%s: output lacks %q: %q", name, w, out)
				}
			}
		}
		srv.Close()
	}
}
