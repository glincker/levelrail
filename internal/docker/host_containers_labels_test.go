package docker_test

import (
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/spec"
)

func TestHostLabelMirrorsMatchSpec(t *testing.T) {
	reserved, instance := docker.HostLabelNames()
	if reserved != spec.ReservedLabelPrefix || instance != spec.InstanceLabelKey {
		t.Fatalf("docker label mirrors drifted: %q %q", reserved, instance)
	}
}
