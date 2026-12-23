package main

import "testing"

func TestContainerInstallWithoutAnEngine(t *testing.T) {
	got := containerInstall(nil, blockerNoSocket, "no engine", "ghcr.io/acme/rail")
	if got.Blocker != blockerNoSocket || got.FixCommand != "- /var/run/docker.sock:/var/run/docker.sock" {
		t.Fatalf("blocker = %+v", got)
	}
	if got.ManualCommand != "docker pull ghcr.io/acme/rail:latest" {
		t.Fatalf("manual = %q", got.ManualCommand)
	}
}
