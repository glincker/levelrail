package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// replyServer answers every request with body and records the methods seen.
func replyServer(t *testing.T, body string) (url string, methods *[]string) {
	t.Helper()
	seen := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, &seen
}

func TestRun_BatchPartialFailuresExitNonZero(t *testing.T) {
	cases := []struct {
		name, body string
		args       []string
	}{
		{"project restart", `{"restarted_count":0,"failed":["worker"]}`, []string{"apps", "projects", "restart", "proj_1"}},
		{"preview teardown", `{"removed":[],"failed":{"web-pr-1":"held"}}`, []string{"apps", "previews", "groups", "teardown", "org/repo", "1"}},
		{"approve batch", `{"batch_id":"b1","approved":[],"failed":[{}]}`, []string{"environments", "promote", "--approve-batch", "b1"}},
		{"certs digest", `{"sent":0,"failed":["ops"]}`, []string{"certs", "digest", "test"}},
		{"system prune", `{"errors":["daemon busy"]}`, []string{"system-prune", "--yes"}},
		{"orphan cleanup", `{"errors":["daemon busy"]}`, []string{"volumes-orphaned-cleanup", "--names", "a"}},
	}
	for _, tc := range cases {
		for _, extra := range [][]string{nil, {"--json"}} {
			url, _ := replyServer(t, tc.body)
			args := append(append(slices.Clone(tc.args), "--api-url", url), extra...)
			var out, errOut bytes.Buffer
			if got := run("levelrail-cli-test", args, &out, &errOut, envMap()); got != exitCheckFailed {
				t.Errorf("%s %v: exit = %d, want %d (stdout=%q stderr=%q)", tc.name, extra, got, exitCheckFailed, out.String(), errOut.String())
			}
			if extra != nil && !json.Valid(out.Bytes()) {
				t.Errorf("%s: stdout = %q, want JSON", tc.name, out.String())
			}
		}
	}
}

func TestRun_VolumesRmNeedsYes(t *testing.T) {
	url, methods := replyServer(t, `{}`)
	var out, errOut bytes.Buffer
	got := run("levelrail-cli-test", []string{"volumes", "rm", "data", "--force", "--api-url", url}, &out, &errOut, envMap())
	if got == exitOK || slices.Contains(*methods, http.MethodDelete) || !strings.Contains(errOut.String(), "--yes") {
		t.Fatalf("exit = %d, methods = %v, stderr = %q", got, *methods, errOut.String())
	}

	stdout, _ := runCLIExpectOK(t, []string{"volumes", "rm", "data", "--yes", "--json", "--api-url", url})
	if !json.Valid([]byte(stdout)) || !slices.Contains(*methods, http.MethodDelete) {
		t.Errorf("stdout = %q, methods = %v, want a JSON result after one DELETE", stdout, *methods)
	}
}

func TestRun_AcknowledgementsHonorJSON(t *testing.T) {
	cases := [][]string{
		{"apps", "secrets", "delete", "web", "K"},
		{"apps", "secrets", "delete", "web", "K", "--apply"},
		{"apps", "secrets", "build-time", "web", "K"},
		{"apps", "secrets", "lock", "web", "K"},
		{"apps", "secrets", "delivery", "web", "K"},
		{"apps", "secrets", "delivery", "web"},
		{"apps", "secrets", "rotation", "remove", "web", "K"},
		{"apps", "integrations", "remove", "web", "att_1"},
	}
	url, _ := replyServer(t, `{"pending":true,"changes":[{"kind":"secret","keys":["K"]}]}`)
	for _, tc := range cases {
		args := append(slices.Clone(tc), "--json", "--api-url", url)
		stdout, _ := runCLIExpectOK(t, args)
		var obj map[string]any
		if err := json.Unmarshal([]byte(stdout), &obj); err != nil {
			t.Errorf("%v: stdout = %q, want one JSON object: %v", tc, stdout, err)
		}
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"error":"denied"}`)
	}))
	defer failing.Close()
	for _, tc := range cases {
		args := append(slices.Clone(tc), "--json", "--api-url", failing.URL)
		var out, errOut bytes.Buffer
		if got := run("levelrail-cli-test", args, &out, &errOut, envMap()); got == exitOK || !json.Valid(out.Bytes()) {
			t.Errorf("%v: exit = %d, stdout = %q, want a JSON error", tc, got, out.String())
		}
	}
}
