package main

import (
	"strings"
	"testing"
)

func TestRun_AppsEmailShowNoneShowsNextCommand(t *testing.T) {
	srv, _ := newRecordingServer(t, `{"attached":false,"env_vars":[]}`)
	stdout, _ := runCLIExpectOK(t, []string{"apps", "email", "show", "web", "--api-url", srv.URL})
	if !strings.Contains(stdout, "apps email attach web PROVIDER_ID") {
		t.Errorf("stdout = %q", stdout)
	}
	stdout, _ = runCLIExpectOK(t, []string{"apps", "email", "show", "web", "--json", "--api-url", srv.URL})
	if !strings.Contains(stdout, `"attached"`) || strings.Contains(stdout, "then:") {
		t.Errorf("json = %q", stdout)
	}
}
