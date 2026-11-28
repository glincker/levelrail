package api

import (
	"context"
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/build/buildahdriver"
)

// buildahProbe is swapped in tests so no real binary is needed.
var buildahProbe = buildahdriver.Check

// doctorCheckBuildDriver warns when build.driver selects buildah but the binary is missing or too old.
func (rt *Router) doctorCheckBuildDriver(ctx context.Context) doctorCheckResource {
	selected := ""
	if rt.runtimeSettings != nil {
		selected = rt.runtimeSettings.String(ctx, KeyBuildDriver)
	}
	return doctorBuildDriverFor(ctx, selected)
}

func doctorBuildDriverFor(ctx context.Context, selected string) doctorCheckResource {
	const code, name = "build_driver", "Build engine"
	if selected != BuildDriverBuildah {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: "Builds use BuildKit through the Docker engine."}
	}
	out, err := buildahProbe(ctx, "")
	if err != nil {
		return doctorCheckResource{
			Code: code, Name: name, Status: doctorStatusWarn,
			Message: fmt.Sprintf("build.driver is buildah but it cannot be used: %v", err),
			Fix:     fmt.Sprintf("Install buildah %s or newer on this host, or set build.driver back to buildkit and restart.", buildahdriver.MinVersion),
		}
	}
	return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: "Builds use Buildah: " + strings.TrimSpace(out)}
}
