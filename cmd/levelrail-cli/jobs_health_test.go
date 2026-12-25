package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_JobsTuneFailsWhenTheChangeAwaitsApproval(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{}`))
			return
		}
		_, _ = w.Write([]byte(`{"min_runs":10,"jobs":[{"app":"web","job_id":"j1","name":"report","runs":10,` +
			`"change":{"field":"timeout_seconds","from":"600","to":"780"},"plan_hash":"h"}]}`))
	}))
	defer api.Close()

	var out, errb bytes.Buffer
	args := []string{"tune", "web/report", "--yes", "--api-url", api.URL, "--token", "t"}
	code := runJobs("levelrail-cli", args, &out, &errb, func(string) (string, bool) { return "", false })
	if code == exitOK || !strings.Contains(errb.String()+out.String(), "waiting for approval") {
		t.Fatalf("code = %d, out = %q, err = %q", code, out.String(), errb.String())
	}
}
