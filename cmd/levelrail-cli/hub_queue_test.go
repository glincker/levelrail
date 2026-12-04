package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const hubQueueJSON = `{"queue_state":"running","slots":{"used":2,"total":2},"running":1,"waiting":1,"blockers":{"slot":1},
"items":[{"id":"dep_2","kind":"build","state":"waiting","app":"web","deploy_id":"dep_2","age_seconds":90,"blocker":{"code":"slot"},"can_cancel":true},
{"id":"run1/test","kind":"pipeline_job","state":"running","app":"api","run_id":"run1","job_key":"test","age_seconds":5,"runner":"builder-1"}],
"runners":[{"id":"n1","name":"builder-1","status":"busy","slots_used":2,"slots_total":2,"builds_waiting":1,"pipeline_jobs":1,"pressure":"ok"}]}`

func TestRun_HubQueue_TableAndQuery(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		if r.URL.Path != "/api/v1/hub/queue" {
			t.Errorf("path = %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(hubQueueJSON))
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"hub", "queue", "--state", "waiting", "--blocker", "slot", "--api-url", srv.URL})
	for _, want := range []string{"Running 1, waiting 1", "dep_2", "waiting for a build slot", "1m30s", "run1/test", "builder-1", "apps deploys cancel"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout missing %q:\n%s", want, stdout)
		}
	}
	for _, want := range []string{"state=waiting", "blocker=slot"} {
		if !strings.Contains(gotQuery, want) {
			t.Errorf("query %q missing %q", gotQuery, want)
		}
	}
}
