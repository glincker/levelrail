package main

import (
	"strings"
	"testing"
)

func TestBuildLocalPlanPinsVersionAndNeverRuns(t *testing.T) {
	p := buildLocalPlan("v1.31.4+k3s1")
	joined := strings.Join(p.Install, "\n")
	if !strings.Contains(joined, "INSTALL_K3S_VERSION='v1.31.4+k3s1'") {
		t.Fatalf("install does not pin the version: %s", joined)
	}
	if strings.Contains(joined, "| sh") {
		t.Fatalf("plan must not pipe a download into a shell: %s", joined)
	}
	if len(p.Uninstall) == 0 || len(p.Notes) == 0 {
		t.Fatal("plan misses uninstall or notes")
	}
}
