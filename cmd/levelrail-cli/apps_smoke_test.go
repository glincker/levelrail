package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_AppsSmokeSetKeepsWhatWasNotNamed(t *testing.T) {
	var put apiclient.SmokeChecksRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		three := 3
		res := apiclient.SmokeChecksResource{SmokeChecksRequest: apiclient.SmokeChecksRequest{
			Checks: []apiclient.SmokeCheck{{Path: "/old", Status: "200"}}, OnFailure: "rollback", Attempts: &three,
		}}
		if r.Method == http.MethodPut {
			if err := json.NewDecoder(r.Body).Decode(&put); err != nil {
				t.Errorf("decode PUT: %v", err)
			}
			res.SmokeChecksRequest = put
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(res)
	}))
	t.Cleanup(srv.Close)

	runCLIExpectOK(t, []string{"apps", "smoke", "set", "web", "--check", "/health=200,204", "--check", "/search?q=1", "--attempts", "default", "--api-url", srv.URL})
	if !put.Enabled || put.OnFailure != "rollback" || put.Attempts != nil || len(put.Checks) != 2 ||
		put.Checks[0] != (apiclient.SmokeCheck{Path: "/health", Status: "200,204"}) || put.Checks[1] != (apiclient.SmokeCheck{Path: "/search?q=1"}) {
		t.Errorf("PUT = %+v", put)
	}
	runCLIExpectOK(t, []string{"apps", "smoke", "off", "web", "--api-url", srv.URL})
	if put.Enabled || len(put.Checks) != 1 {
		t.Errorf("PUT for off = %+v, want disabled with the paths kept", put)
	}
	if code := run("levelrail-cli-test", []string{"apps", "smoke", "set", "web", "--on-failure", "delete", "--api-url", srv.URL}, io.Discard, io.Discard, envMap()); code != exitValidation {
		t.Errorf("bad action exit = %d, want %d", code, exitValidation)
	}
}

func TestRun_AppsSmokeRunExitsNonZeroUnlessPassed(t *testing.T) {
	for status, want := range map[string]int{"passed": exitOK, "failed": exitDeployNotHealthy, "skipped": exitDeployNotHealthy} {
		srv := newListEchoServer(t, nil, apiclient.SmokeManualRunResource{Run: apiclient.SmokeRunResource{
			Status: status, Results: []apiclient.SmokeResult{{Path: "/", Outcome: status, Error: "bad\x1b[2J"}},
		}})
		t.Cleanup(srv.Close)
		var out strings.Builder
		if code := run("levelrail-cli-test", []string{"apps", "smoke", "run", "web", "--api-url", srv.URL}, &out, io.Discard, envMap()); code != want {
			t.Errorf("%s: exit = %d, want %d", status, code, want)
		}
		if strings.Contains(out.String(), "\x1b") {
			t.Errorf("%s: escape codes reach the terminal: %q", status, out.String())
		}
	}
}

func TestRun_AppsSmokeResultExitCode(t *testing.T) {
	for state, want := range map[string]int{"passed": exitOK, "failed": exitDeployNotHealthy, "off": exitOK} {
		srv := newListEchoServer(t, nil, apiclient.DeploySmokeResource{DeployID: "dep_1", State: state})
		t.Cleanup(srv.Close)
		if code := run("levelrail-cli-test", []string{"apps", "smoke", "result", "web", "--api-url", srv.URL}, io.Discard, io.Discard, envMap()); code != want {
			t.Errorf("%s: exit = %d, want %d", state, code, want)
		}
	}
}

func TestRun_AppsSmokeResultWaitPollsPending(t *testing.T) {
	old := smokePollInterval
	smokePollInterval = time.Millisecond
	t.Cleanup(func() { smokePollInterval = old })
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		state := "pending"
		if len(paths) > 1 {
			state = "passed"
		}
		_ = json.NewEncoder(w).Encode(apiclient.DeploySmokeResource{DeployID: "dep_1", State: state})
	}))
	t.Cleanup(srv.Close)

	runCLIExpectOK(t, []string{"apps", "smoke", "result", "web", "--wait", "--timeout", "10s", "--api-url", srv.URL})
	if len(paths) != 2 || !strings.Contains(paths[1], "/deploys/dep_1/") {
		t.Errorf("requests = %v, want a second poll of dep_1", paths)
	}
}

func TestRun_AppsSmokeSetFromHealth(t *testing.T) {
	for name, tc := range map[string]struct {
		probe *apiclient.ServiceProbe
		ok    bool
	}{
		"http": {&apiclient.ServiceProbe{Path: "/ready", ExpectedStatus: "200"}, true},
		"exec": {&apiclient.ServiceProbe{Exec: []string{"true"}}, false},
		"none": {nil, false},
	} {
		var put apiclient.SmokeChecksRequest
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/health") {
				_ = json.NewEncoder(w).Encode(apiclient.AppHealthResource{Health: &apiclient.ServiceHealth{Readiness: tc.probe}})
				return
			}
			if r.Method == http.MethodPut {
				if err := json.NewDecoder(r.Body).Decode(&put); err != nil {
					t.Errorf("decode PUT: %v", err)
				}
			}
			_ = json.NewEncoder(w).Encode(apiclient.SmokeChecksResource{SmokeChecksRequest: put})
		}))
		t.Cleanup(srv.Close)
		code := run("levelrail-cli-test", []string{"apps", "smoke", "set", "web", "--from-health", "--api-url", srv.URL}, io.Discard, io.Discard, envMap())
		if tc.ok {
			if code != exitOK || len(put.Checks) != 1 || put.Checks[0] != (apiclient.SmokeCheck{Path: "/ready", Status: "200"}) {
				t.Errorf("%s: exit = %d, PUT = %+v", name, code, put)
			}
		} else if code != exitValidation || put.Enabled {
			t.Errorf("%s: exit = %d, PUT = %+v, want a validation error and no write", name, code, put)
		}
	}
}

func TestRun_AppsSmokeSetContains(t *testing.T) {
	var put apiclient.SmokeChecksRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			_ = json.NewDecoder(r.Body).Decode(&put)
		}
		_ = json.NewEncoder(w).Encode(apiclient.SmokeChecksResource{SmokeChecksRequest: put})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "smoke", "set", "web", "--check", "/health", "--contains", "ready", "--api-url", srv.URL})
	if len(put.Checks) != 1 || put.Checks[0].Contains != "ready" {
		t.Errorf("put = %+v, want the text on the check", put.Checks)
	}
	if !strings.Contains(stdout, `body containing "ready"`) {
		t.Errorf("stdout = %q, want the text shown", stdout)
	}
}
