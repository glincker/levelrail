package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
