package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestScheduledTaskRerunSendsVariables(t *testing.T) {
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"id":"job_1"}`)
	}))
	defer srv.Close()

	none := func(string) (string, bool) { return "", false }
	var out, errOut bytes.Buffer
	code := runAppsScheduledTasksRerun("lr", []string{"web", "sct_1", "run_1", "--env", "A=1", "--env", "B=x=y", "--api-url", srv.URL, "--token", "t"}, &out, &errOut, none)
	if code != exitOK || !strings.Contains(body, `"env":{"A":"1","B":"x=y"}`) {
		t.Fatalf("exit = %d, body = %s, stderr = %s", code, body, errOut.String())
	}

	errOut.Reset()
	code = runAppsScheduledTasksRerun("lr", []string{"web", "sct_1", "run_1", "--env", "hunter2", "--api-url", srv.URL, "--token", "t"}, &out, &errOut, none)
	if code != exitUsage || strings.Contains(errOut.String(), "hunter2") {
		t.Fatalf("exit = %d, stderr = %s", code, errOut.String())
	}
}
