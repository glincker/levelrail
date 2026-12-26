package main

import (
	"strings"
	"testing"
)

func TestRun_DomainsStandalone_AddPrintsNext(t *testing.T) {
	srv, _ := standaloneServer(t)
	stdout, _ := runCLIExpectOK(t, []string{"domains", "standalone", "add", "test.example.com", "--target", "127.0.0.1:3000", "--confirm", "--api-url", srv.URL})
	if !strings.Contains(stdout, "domains check test.example.com\n") {
		t.Errorf("stdout = %q, want the next command", stdout)
	}
}
