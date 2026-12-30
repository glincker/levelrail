package main

import (
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestDeploySpark(t *testing.T) {
	got := deploySpark([]apiclient.DeploymentDay{{Total: 0}, {Total: 1}, {Total: 8}})
	if want := ".▁█"; got != want {
		t.Fatalf("deploySpark = %q, want %q", got, want)
	}
}
