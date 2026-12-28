package main

import (
	"strings"
	"testing"
)

func TestRun_AppsProcessesRetryReleaseConfirms(t *testing.T) {
	const confirmation = "retry requested for web"
	srv, got := newRecordingServer(t, `{}`)
	args := []string{"apps", "processes", "web", "--api-url", srv.URL}

	stdout, _ := runCLIExpectOK(t, append(args, "--retry-release"))
	if !strings.Contains(stdout, confirmation) {
		t.Errorf("stdout = %q, want %q", stdout, confirmation)
	}
	if first := (*got)[0]; first.method != "POST" || first.path != "/api/v1/apps/web/processes/release/retry" {
		t.Errorf("first request = %+v, want the retry", first)
	}
	for _, extra := range []string{"--json", ""} {
		plain := append([]string{}, args...)
		if extra != "" {
			plain = append(plain, "--retry-release", extra)
		}
		if stdout, _ := runCLIExpectOK(t, plain); strings.Contains(stdout, confirmation) {
			t.Errorf("stdout with %q = %q, want no confirmation", extra, stdout)
		}
	}
}
