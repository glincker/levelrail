package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

type jobRFFake struct {
	mu        sync.Mutex
	posts     []string
	runStatus int
	failApp   string
	runResult string
	lands     bool
	// edit changes the first job; again is true for the read just before the start.
	edit func(job *scheduledTaskResource, again bool)
}

func (f *jobRFFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now().UTC()
	old := now.Add(-72 * time.Hour)
	job := func(id, status string, enabled bool) scheduledTaskResource {
		return scheduledTaskResource{ID: id, Name: id, Command: []string{"run", id}, Enabled: enabled, LastRunAt: &now, LastRunStatus: status}
	}
	chained := job("chained", "failed", true)
	chained.AfterJob = "bad"
	stale := job("stale", "failed", true)
	stale.LastRunAt = &old
	tasks := []scheduledTaskResource{job("bad", "failed", true), job("late", "timeout", true), job("fine", "success", true), job("off", "failed", false), chained, stale}
	if f.edit != nil {
		f.edit(&tasks[0], r.Method == http.MethodGet && len(strings.Split(r.URL.Path, "/")) == 7)
	}

	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/apps"), "/")
	switch {
	case r.URL.Path == "/api/v1/apps":
		_ = json.NewEncoder(w).Encode([]map[string]string{{"name": "web"}, {"name": "locked"}, {"name": "api"}})
	case parts[1] == "locked":
		w.WriteHeader(http.StatusForbidden)
	case r.Method == http.MethodPost:
		f.posts = append(f.posts, parts[3])
		if f.runStatus != 0 && (f.failApp == "" || f.failApp == parts[1]) {
			w.WriteHeader(f.runStatus)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(scheduledTaskResource{ID: parts[3], RunID: "run_" + parts[3]})
	case len(parts) == 3:
		_ = json.NewEncoder(w).Encode(tasks)
	case len(parts) == 4:
		i := slices.IndexFunc(tasks, func(t scheduledTaskResource) bool { return t.ID == parts[3] })
		_ = json.NewEncoder(w).Encode(tasks[i])
	case len(parts) == 5:
		runs := []jobRunResource{}
		if f.lands && slices.Contains(f.posts, parts[3]) {
			runs = append(runs, jobRunResource{ID: "run_new", Status: "running", Trigger: "api"})
		}
		_ = json.NewEncoder(w).Encode(runs)
	default:
		_ = json.NewEncoder(w).Encode(jobRunResource{ID: parts[5], Status: f.runResult, Output: "SECRET"})
	}
}

func TestRun_AppsScheduledTasksRunFailed(t *testing.T) {
	tests := []struct {
		name      string
		args      []string
		fake      jobRFFake
		wantExit  int
		wantPosts []string
		want      map[string]string
	}{
		{
			name: "dry run writes nothing", args: []string{"--dry-run"}, wantExit: exitAPIError,
			want: map[string]string{"web/bad": jobRFPlanned, "web/late": jobRFPlanned, "web/off": jobRFLeftOut, "web/chained": jobRFLeftOut, "locked/": jobRFNotChecked},
		},
		{name: "no terminal without yes", wantExit: exitValidation},
		{
			name: "started without wait", args: []string{"--yes", "--app", "web"}, wantExit: exitOK,
			wantPosts: []string{"bad", "late"}, want: map[string]string{"web/bad": jobRFStarted, "web/late": jobRFStarted},
		},
		{
			name: "run fails again", args: []string{"--yes", "--app", "web", "--wait"}, fake: jobRFFake{runResult: "failed"}, wantExit: exitDeployFailed,
			wantPosts: []string{"bad", "late"}, want: map[string]string{"web/bad": jobRFFailed},
		},
		{
			name: "wait limit", args: []string{"--yes", "--app", "web", "--wait", "--wait-timeout", "20ms", "--poll", "5ms"}, fake: jobRFFake{runResult: "running"}, wantExit: exitDeployTimeout,
			wantPosts: []string{"bad", "late"}, want: map[string]string{"web/bad": jobRFStillRunning},
		},
		{
			name: "403 drops only that app", args: []string{"--yes"}, fake: jobRFFake{runStatus: http.StatusForbidden, failApp: "api"}, wantExit: exitAPIError,
			wantPosts: []string{"bad", "bad", "late"}, want: map[string]string{"api/bad": jobRFRefused, "api/late": jobRFRefused, "web/bad": jobRFStarted, "web/late": jobRFStarted},
		},
		{
			name: "rate limit stops", args: []string{"--yes", "--app", "web"}, fake: jobRFFake{runStatus: http.StatusTooManyRequests}, wantExit: exitAPIError,
			wantPosts: []string{"bad"}, want: map[string]string{"web/bad": jobRFRefused, "web/late": jobRFNotTried},
		},
		{
			name: "unclear answer is not resent", args: []string{"--yes", "--app", "web"}, fake: jobRFFake{runStatus: http.StatusBadGateway}, wantExit: exitAPIError,
			wantPosts: []string{"bad", "late"}, want: map[string]string{"web/bad": jobRFUnclear},
		},
		{
			name: "unclear answer found in history", args: []string{"--yes", "--app", "web"}, fake: jobRFFake{runStatus: http.StatusBadGateway, lands: true}, wantExit: exitOK,
			wantPosts: []string{"bad", "late"}, want: map[string]string{"web/bad": jobRFStarted},
		},
		{
			name: "http body changed since the plan", args: []string{"--yes", "--app", "web"}, wantExit: exitOK,
			fake: jobRFFake{edit: func(job *scheduledTaskResource, again bool) {
				job.HTTP = &apiclient.JobHTTP{Method: "POST", Path: "/charge", Body: "one"}
				if again {
					job.HTTP.Body = "all"
				}
			}},
			wantPosts: []string{"late"}, want: map[string]string{"web/bad": jobRFLeftOut, "web/late": jobRFStarted},
		},
		{
			name: "mode changed since the plan", args: []string{"--yes", "--app", "web"}, wantExit: exitOK,
			fake: jobRFFake{edit: func(job *scheduledTaskResource, again bool) {
				job.Mode = "exec"
				if again {
					job.Mode = "fresh"
				}
			}},
			wantPosts: []string{"late"}, want: map[string]string{"web/bad": jobRFLeftOut},
		},
		{
			name: "unchanged http job starts", args: []string{"--yes", "--app", "web"}, wantExit: exitOK,
			fake: jobRFFake{edit: func(job *scheduledTaskResource, _ bool) {
				job.HTTP = &apiclient.JobHTTP{Method: "POST", Path: "/charge?full=1", Headers: []apiclient.JobHeader{{Name: "X-Run", Value: "1"}}}
			}},
			wantPosts: []string{"bad", "late"}, want: map[string]string{"web/bad": jobRFStarted},
		},
		{name: "bad query starts nothing", args: []string{"--yes", "--query", "jobs[?bad syntax"}, wantExit: exitValidation},
	}
	for i := range tests {
		tc := &tests[i]
		t.Run(tc.name, func(t *testing.T) {
			fake := &tc.fake
			srv := httptest.NewServer(fake)
			defer srv.Close()

			args := append([]string{"apps", "scheduled-tasks", "run-failed", "--json", "--api-url", srv.URL}, tc.args...)
			var stdout, stderr bytes.Buffer
			got := run("levelrail-cli-test", args, &stdout, &stderr, envMap())
			if got != tc.wantExit {
				t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, tc.wantExit, stdout.String(), stderr.String())
			}
			if !slices.Equal(fake.posts, tc.wantPosts) {
				t.Errorf("started = %v, want %v", fake.posts, tc.wantPosts)
			}
			if strings.Contains(stdout.String()+stderr.String(), "SECRET") {
				t.Error("job output was printed")
			}
			if tc.want == nil {
				return
			}
			var res jobRFResult
			if err := json.Unmarshal(stdout.Bytes(), &res); err != nil {
				t.Fatalf("stdout is not one JSON document: %v (%q)", err, stdout.String())
			}
			results := map[string]string{}
			for _, row := range res.Jobs {
				results[row.App+"/"+row.Job] = row.Result
			}
			for key, want := range tc.want {
				if results[key] != want {
					t.Errorf("%s = %q, want %q (all: %v)", key, results[key], want, results)
				}
			}
			if results["web/fine"] != "" || results["web/stale"] != "" {
				t.Errorf("jobs that succeeded or failed before the window were listed: %v", results)
			}
		})
	}
}

func TestJobRFSince(t *testing.T) {
	now := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		in      string
		want    time.Time
		wantErr bool
	}{
		{in: "24h", want: now.Add(-24 * time.Hour)},
		{in: "7d", want: now.Add(-7 * 24 * time.Hour)},
		{in: "2026-01-09T22:00:00+01:00", want: time.Date(2026, 1, 9, 21, 0, 0, 0, time.UTC)},
		{in: "2026-01-09T22:00:00", wantErr: true},
		{in: "-1h", wantErr: true},
	}
	for _, tc := range tests {
		got, err := jobRFSince(tc.in, now)
		if (err != nil) != tc.wantErr || !got.Equal(tc.want) {
			t.Errorf("jobRFSince(%q) = %v, %v", tc.in, got, err)
		}
	}
}
