package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func waitServer(t *testing.T, outcomes []string, paths *[]string) *httptest.Server {
	t.Helper()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*paths = append(*paths, r.URL.Path)
		i := min(int(calls.Add(1))-1, len(outcomes)-1)
		d := deployAttemptResource{ID: "dep_9", ServiceName: "web", Status: "running", Outcome: outcomes[i]}
		if outcomes[i] == "failed" {
			d.Status = "failed"
			d.Failure = &apiclient.DeployFailure{Code: "health_check_failed", Cause: "never ready", SuggestedFix: "raise timeout", DocsURL: "/deploy-failures#health_check_failed"}
		}
		_ = json.NewEncoder(w).Encode(d)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRun_AppsDeploysWait(t *testing.T) {
	tests := []struct {
		name     string
		outcomes []string
		extra    []string
		wantExit int
		wantOut  string
	}{
		{"healthy", []string{"in_progress", "healthy"}, nil, exitOK, "healthy"},
		{"failed exits 7 with the failure", []string{"failed"}, nil, exitDeployNotHealthy, "health_check_failed"},
		{"canceled exits 7", []string{"canceled"}, nil, exitDeployNotHealthy, "canceled"},
		{"timeout exits 6", []string{"in_progress"}, []string{"--timeout", "30ms"}, exitDeployTimeout, "timed out"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var paths []string
			srv := waitServer(t, tc.outcomes, &paths)
			args := append([]string{"apps", "deploys", "wait", "web", "--poll-interval", "5ms", "--api-url", srv.URL}, tc.extra...)
			var stdout, stderr bytes.Buffer
			got := run("levelrail-cli-test", args, &stdout, &stderr, envMap())
			if got != tc.wantExit {
				t.Fatalf("exit = %d, want %d (stderr %q)", got, tc.wantExit, stderr.String())
			}
			if !strings.Contains(stdout.String(), tc.wantOut) {
				t.Errorf("stdout %q missing %q", stdout.String(), tc.wantOut)
			}
			if want := "dashboard: " + srv.URL + "/deployments?d=dep_9"; !strings.Contains(stdout.String(), want) {
				t.Errorf("stdout %q missing %q", stdout.String(), want)
			}
			// The fix lookup and the freeze check are app level; every other follow-up reads dep_9.
			for _, p := range paths[min(1, len(paths)):] {
				if !strings.HasSuffix(p, "/diagnose") && !strings.HasSuffix(p, "/deploy-freeze") && p != "/api/v1/apps/web" && !strings.HasPrefix(p, "/api/v1/apps/web/deploys/dep_9") {
					t.Errorf("latest not pinned to the concrete id: %v", paths)
				}
			}
		})
	}
}

func TestRun_AppsDeploysWait_FrozenAfterRefusedDeploy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/deploy-freeze") {
			_, _ = w.Write([]byte(`{"windows":[],"status":{"frozen":true,"reason":"release freeze"}}`))
			return
		}
		_ = json.NewEncoder(w).Encode(deployAttemptResource{ID: "dep_old", ServiceName: "web", Status: "succeeded", Outcome: "healthy"})
	}))
	t.Cleanup(srv.Close)
	for _, tc := range []struct {
		name     string
		extra    []string
		wantExit int
	}{
		{"implicit latest is blocked", nil, exitDeployNotHealthy},
		{"explicit id still reports healthy", []string{"dep_old"}, exitOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"apps", "deploys", "wait", "web"}, tc.extra...)
			args = append(args, "--poll-interval", "5ms", "--api-url", srv.URL)
			var stdout, stderr bytes.Buffer
			if got := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); got != tc.wantExit {
				t.Fatalf("exit = %d, want %d (stdout %q stderr %q)", got, tc.wantExit, stdout.String(), stderr.String())
			}
			if tc.wantExit != exitOK && !strings.Contains(stderr.String(), "frozen") {
				t.Errorf("stderr %q should name the freeze", stderr.String())
			}
		})
	}
}

func TestRun_AppsDeploysWait_CrashLoopLine(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/apps/web/deploys" {
			_, _ = w.Write([]byte(`[{"type":"Ready","status":"False","reason":"CrashLoopBackOff","message":"\"web-1\" keeps exiting (3 restarts), next restart in 20s","last_transition_time":"2026-10-24T10:00:00Z"}]`))
			return
		}
		_ = json.NewEncoder(w).Encode(deployAttemptResource{ID: "dep_9", ServiceName: "web", Status: "failed", Outcome: "failed",
			Failure: &apiclient.DeployFailure{Code: "container_crashed", Cause: "exited"}})
	}))
	t.Cleanup(srv.Close)
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"apps", "deploys", "wait", "web", "dep_9", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	if got != exitDeployNotHealthy {
		t.Fatalf("exit = %d, want %d (stderr %q)", got, exitDeployNotHealthy, stderr.String())
	}
	if want := "crash loop detected: the release restarted 3 times, next retry in 20s"; !strings.Contains(stdout.String(), want) {
		t.Errorf("stdout %q missing %q", stdout.String(), want)
	}
}

func TestCrashLoopLine(t *testing.T) {
	if got := crashLoopLine(nil, false); got != "" {
		t.Errorf("healthy app got %q", got)
	}
	if got := crashLoopLine(nil, true); !strings.Contains(got, "container crash") {
		t.Errorf("crash without backoff got %q", got)
	}
}

func TestDeployProgress_PrintsChangesAndSlowElapsedLines(t *testing.T) {
	var buf bytes.Buffer
	env := func(k string) (string, bool) { return "1ns", k == envDeployWaitProgress }
	progress := deployProgress(&buf, "web", env)
	progress(apiclient.DeployAttemptResource{ID: "d1", Status: "building"})
	time.Sleep(time.Millisecond)
	progress(apiclient.DeployAttemptResource{ID: "d1", Status: "building"})
	progress(apiclient.DeployAttemptResource{ID: "d1", Status: "rolling_out", Phase: "running"})
	for _, want := range []string{`deploy d1 of "web": building`, "still waiting on deploy d1", "rolling_out, phase running"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("progress = %q, want %q", buf.String(), want)
		}
	}
}

func TestRun_AppsDeploy_Wait(t *testing.T) {
	old := deployWaitPoll
	deployWaitPoll = time.Millisecond
	t.Cleanup(func() { deployWaitPoll = old })

	created := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost:
			created = true
			_, _ = w.Write([]byte(`{"name":"web","image":"img:2"}`))
		case r.URL.Path == "/api/v1/apps/web/deploys/dep_2":
			_, _ = w.Write([]byte(`{"id":"dep_2","outcome":"failed","status":"failed"}`))
		case strings.HasSuffix(r.URL.Path, "/deploy-attempts"):
			if created {
				_, _ = w.Write([]byte(`[{"id":"dep_2"},{"id":"dep_1"}]`))
				return
			}
			_, _ = w.Write([]byte(`[{"id":"dep_1"}]`))
		default:
			_, _ = w.Write([]byte(`{"name":"web","image":"img:1"}`))
		}
	}))
	t.Cleanup(srv.Close)

	var out, errb bytes.Buffer
	got := run("levelrail-cli-test", []string{"apps", "deploy", "web", "--image", "img:2", "--wait", "--timeout", "20s", "--json", "--api-url", srv.URL}, &out, &errb, envMap())
	if got != exitDeployNotHealthy {
		t.Fatalf("exit = %d, want %d (stderr=%q)", got, exitDeployNotHealthy, errb.String())
	}
	var res deploysWaitResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil || res.DeployID != "dep_2" {
		t.Errorf("stdout = %q, want one result document for dep_2 (%v)", out.String(), err)
	}
}

func TestRun_WaitHeldForApprovalIsNotSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/promote/preview"):
			_, _ = w.Write([]byte(`{"target_app":"web-prod"}`))
		case r.Method == http.MethodPost:
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"pending_approval":{"id":"dap_1"}}`))
		case strings.HasSuffix(r.URL.Path, "/deploy-attempts"):
			_, _ = w.Write([]byte(`[]`))
		default:
			_, _ = w.Write([]byte(`{"name":"web","image":"img:1"}`))
		}
	}))
	t.Cleanup(srv.Close)

	for name, args := range map[string][]string{
		"deploy":  {"apps", "deploy", "web", "--image", "img:2", "--confirm"},
		"promote": {"apps", "promote", "web", "--to", "env_prod", "--confirm"},
	} {
		for _, wait := range []bool{false, true} {
			want, argv := exitOK, append([]string{}, args...)
			if wait {
				want, argv = exitDeployNotHealthy, append(argv, "--wait")
			}
			var out, errb bytes.Buffer
			got := run("levelrail-cli-test", append(argv, "--json", "--api-url", srv.URL), &out, &errb, envMap())
			if got != want {
				t.Errorf("%s wait=%v: exit = %d, want %d (stderr=%q)", name, wait, got, want, errb.String())
			}
			if !strings.Contains(out.String(), "dap_1") {
				t.Errorf("%s wait=%v: stdout = %q, want the approval", name, wait, out.String())
			}
		}
	}
}

func TestPrintDeploysWaitHuman_URLAndSmoke(t *testing.T) {
	var out bytes.Buffer
	printDeploysWaitHuman(&out, deploysWaitResult{App: "web", DeployID: "dep_9", Status: "healthy"}, "1m")
	if s := out.String(); strings.Contains(s, "url:") || strings.Contains(s, "smoke") {
		t.Errorf("expected no url or smoke line:\n%s", s)
	}
	for state, want := range map[string]string{"passed": "smoke checks: passed", "failed": "smoke checks: failed", "pending": "still running"} {
		out.Reset()
		printDeploysWaitHuman(&out, deploysWaitResult{App: "web", DeployID: "dep_9", Status: "healthy", URL: "https://web.example.com", Smoke: &apiclient.DeploySmokeResource{State: state}}, "1m")
		for _, w := range []string{want, "url: https://web.example.com"} {
			if !strings.Contains(out.String(), w) {
				t.Errorf("%s: missing %q:\n%s", state, w, out.String())
			}
		}
	}
}

func TestRun_AppsDeploysWait_MessageAndDashboardLink(t *testing.T) {
	var sent apiclient.DeployTriggerRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			_ = json.NewDecoder(r.Body).Decode(&sent)
			_, _ = w.Write([]byte(`{"name":"web","image":"img:2","deploy_id":"dep_9"}`))
			return
		}
		_, _ = w.Write([]byte(`{"name":"web","image":"img:1"}`))
	}))
	t.Cleanup(srv.Close)

	var out, errb bytes.Buffer
	got := run("levelrail-cli-test", []string{"apps", "deploy", "web", "--image", "img:2", "--message", "fix checkout", "--json", "--api-url", srv.URL}, &out, &errb, envMap())
	if got != exitOK || sent.Message != "fix checkout" {
		t.Fatalf("exit = %d, sent message %q (stderr %q)", got, sent.Message, errb.String())
	}
	if want := `/deployments?d=dep_9"`; !strings.Contains(out.String(), `"web_url"`) || !strings.Contains(out.String(), want) {
		t.Errorf("stdout %q missing web_url ending %s", out.String(), want)
	}
}
