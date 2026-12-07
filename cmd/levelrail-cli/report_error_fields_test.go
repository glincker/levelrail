package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestReportErrorShowsRequestIDAndFix(t *testing.T) {
	// The error path reads the user config dir and package globals, so isolate both.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	prevProg, prevJSON := cliProg, errorsAsJSON
	t.Cleanup(func() { cliProg, errorsAsJSON = prevProg, prevJSON })
	errorsAsJSON = false
	err := &apiError{StatusCode: 404, Message: "app not found", Code: "not_found", RequestID: "req_abc", Fix: "run apps list"}
	var stdout, stderr bytes.Buffer
	if code := reportError(&stdout, &stderr, false, err); code != exitAPIError {
		t.Fatalf("exit = %d, want %d", code, exitAPIError)
	}
	out := stderr.String()
	if !strings.Contains(out, "next: run apps list\n") || !strings.HasSuffix(out, "request id: req_abc\n") {
		t.Fatalf("stderr = %q", out)
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q, want empty", stdout.String())
	}
}

func TestReportErrorHumanOmitsEmptyFields(t *testing.T) {
	var stdout, stderr bytes.Buffer
	reportError(&stdout, &stderr, false, &apiError{StatusCode: 500, Message: "x"})
	if strings.Contains(stderr.String(), "request id") || strings.Contains(stderr.String(), "next:") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestReportErrorJSONIncludesFields(t *testing.T) {
	err := &apiError{StatusCode: 404, Message: "app not found", Code: "not_found", RequestID: "req_abc", Fix: "run apps list"}
	var stdout, stderr bytes.Buffer
	reportError(&stdout, &stderr, true, err)
	var got map[string]any
	if jerr := json.Unmarshal(stdout.Bytes(), &got); jerr != nil {
		t.Fatal(jerr)
	}
	if got["code"] != "not_found" || got["api_code"] != "not_found" || got["request_id"] != "req_abc" || got["fix"] != "run apps list" || got["exit_code"] != float64(exitAPIError) {
		t.Fatalf("json = %v", got)
	}
}

func TestReportErrorTextPrintsNextAndRequestIDOn5xx(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	err := &apiError{StatusCode: 503, Message: "Docker is not responding", Code: "docker_unavailable", RequestID: "req_5xx", Fix: "Start Docker, then re-check"}
	var stdout, stderr bytes.Buffer
	reportError(&stdout, &stderr, false, err)
	out := stderr.String()
	if !strings.Contains(out, "next: Start Docker, then re-check\n") || !strings.Contains(out, "request id: req_5xx\n") {
		t.Fatalf("stderr = %q", out)
	}
}
