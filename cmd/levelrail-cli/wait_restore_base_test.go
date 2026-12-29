package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestVolumeRestoreAndBaseBackupWait(t *testing.T) {
	cases := []struct {
		name, status, timeout string
		want                  int
	}{
		{"succeeded", "succeeded", "5s", exitOK},
		{"failed", "failed", "5s", exitDeployFailed},
		{"timeout", "running", "20ms", exitDeployTimeout},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			row := `{"id":"op1","status":"` + tc.status + `","error":"disk full"}`
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == http.MethodPost {
					_, _ = w.Write([]byte(`{"id":"op1","status":"running"}`))
					return
				}
				_, _ = w.Write([]byte("[" + row + "]"))
			}))
			defer srv.Close()
			env := func(string) (string, bool) { return "", false }
			tail := []string{"--wait", "--timeout", tc.timeout, "--api-url", srv.URL, "--token", "t"}
			var out, errOut bytes.Buffer
			code := runAppVolumeBackupsRestore("levelrail", append([]string{"web", "data", "--backup", "b1", "--confirm", "web/data"}, tail...), &out, &errOut, env, strings.NewReader(""))
			if code != tc.want {
				t.Fatalf("restore exit %d, want %d: %s%s", code, tc.want, out.String(), errOut.String())
			}
			out.Reset()
			code = runPITRBaseBackupsTrigger("levelrail", append([]string{"main", "--target", "t1"}, tail...), &out, &errOut, env)
			if code != tc.want {
				t.Fatalf("base backup exit %d, want %d: %s%s", code, tc.want, out.String(), errOut.String())
			}
		})
	}
}
