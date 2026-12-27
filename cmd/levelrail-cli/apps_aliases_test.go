package main

import (
	"strings"
	"testing"
)

func TestRun_AppsAliasesEmptyShowsNextCommand(t *testing.T) {
	srv, _ := newRecordingServer(t, `{"aliases":[]}`)
	stdout, _ := runCLIExpectOK(t, []string{"apps", "aliases", "web", "--api-url", srv.URL})
	if !strings.Contains(stdout, "apps aliases web --set NAME") {
		t.Errorf("stdout = %q", stdout)
	}
	stdout, _ = runCLIExpectOK(t, []string{"apps", "aliases", "web", "--json", "--api-url", srv.URL})
	if !strings.Contains(stdout, `"aliases"`) || strings.Contains(stdout, "add one") {
		t.Errorf("json = %q", stdout)
	}
}
