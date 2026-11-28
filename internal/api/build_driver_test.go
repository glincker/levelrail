package api

import (
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// The default must keep today's BuildKit path, which is the only one that applies the Podman refusal.
func TestBuildDriverSettingDefaultsToBuildKit(t *testing.T) {
	for _, d := range runtimesettings.Definitions() {
		if d.Key != KeyBuildDriver {
			continue
		}
		if d.Default != build.DriverBuildKit {
			t.Fatalf("default %q, want %q", d.Default, build.DriverBuildKit)
		}
		if !slices.Equal(d.AllowedStrings, []string{build.DriverBuildKit, BuildDriverBuildah, BuildDriverKo}) {
			t.Fatalf("allowed values %v", d.AllowedStrings)
		}
		if d.Apply != runtimesettings.ApplyRestart {
			t.Fatalf("apply %q, want restart", d.Apply)
		}
		return
	}
	t.Fatal("build.driver is not registered")
}
