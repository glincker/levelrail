package docker

import (
	"testing"

	"github.com/docker/docker/api/types/container"
)

func TestHardeningNoNewPrivilegesOverride(t *testing.T) {
	h := HardeningConfig{Mode: HardeningEnforce}
	def := &container.HostConfig{}
	h.apply(def, ContainerSpec{})
	if len(def.SecurityOpt) != 1 || def.SecurityOpt[0] != securityOptNoNewPrivileges {
		t.Fatalf("default must keep no-new-privileges, got %v", def.SecurityOpt)
	}
	off := &container.HostConfig{}
	h.apply(off, ContainerSpec{NoNewPrivilegesOff: true})
	if len(off.SecurityOpt) != 0 {
		t.Fatalf("override must drop it, got %v", off.SecurityOpt)
	}
}
