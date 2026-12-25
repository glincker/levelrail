package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_BackupsCancel(t *testing.T) {
	var got string
	status, body := http.StatusAccepted, `{"id":"x","status":"canceling"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Method + " " + r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()

	for id, want := range map[string]string{
		"bkh_1":  "POST /api/v1/backups/runs/bkh_1/cancel",
		"rsh_1":  "POST /api/v1/backups/restores/rsh_1/cancel",
		"bkdAb1": "POST /api/v1/backups/drills/bkdAb1/cancel",
	} {
		stdout, _ := runCLIExpectOK(t, []string{"backups", "cancel", id, "--api-url", srv.URL})
		if got != want || !strings.Contains(stdout, "canceling") {
			t.Errorf("%s: request %q stdout %q", id, got, stdout)
		}
	}

	status, body = http.StatusConflict, `{"error":"the restore is already replacing data"}`
	var stdout, stderr bytes.Buffer
	if code := run("levelrail-cli-test", []string{"backups", "cancel", "rsh_1", "--api-url", srv.URL}, &stdout, &stderr, envMap()); code == exitOK || !strings.Contains(stderr.String(), "already replacing data") {
		t.Errorf("refused cancel exit = %d stderr = %q", code, stderr.String())
	}
	if code := run("levelrail-cli-test", []string{"backups", "cancel"}, &stdout, &stderr, envMap()); code != exitUsage {
		t.Errorf("no id exit = %d", code)
	}
}
