package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_JobsRunWaitPrintsOutputAndFails(t *testing.T) {
	for _, args := range [][]string{{"jobs", "run", "web", "nightly"}, {"apps", "scheduled-tasks", "run", "web", "nightly"}} {
		polls := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodPost {
				w.WriteHeader(http.StatusAccepted)
				_ = json.NewEncoder(w).Encode(scheduledTaskResource{ID: "sct_1", RunID: "run_1"})
				return
			}
			polls++
			run := jobRunResource{ID: "run_1", Status: "running"}
			if polls > 1 {
				run.Status, run.Output = "failed", "boom"
			}
			_ = json.NewEncoder(w).Encode(run)
		}))

		var stdout, stderr bytes.Buffer
		got := run("levelrail-cli-test", append(args, "--wait", "--poll", "1ms", "--api-url", srv.URL), &stdout, &stderr, envMap())
		srv.Close()
		if got != exitDeployFailed || !strings.Contains(stdout.String(), "boom") {
			t.Errorf("%v: exit = %d, stdout = %q, stderr = %q; want exit %d with the run output", args, got, stdout.String(), stderr.String(), exitDeployFailed)
		}
	}
}
