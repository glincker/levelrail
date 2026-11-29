package api

import (
	"context"
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/build/buildahdriver"
	"github.com/glincker/levelrail/internal/build/kodriver"
)

// buildahProbe is swapped in tests so no real binary is needed.
var (
	buildahProbe = buildahdriver.Check
	koProbe      = kodriver.Check
)

// doctorCheckBuildDriver warns when build.driver selects buildah or ko but the binary is missing or too old.
func (rt *Router) doctorCheckBuildDriver(ctx context.Context) doctorCheckResource {
	selected := ""
	if rt.runtimeSettings != nil {
		selected = rt.runtimeSettings.String(ctx, KeyBuildDriver)
	}
	return doctorBuildDriverFor(ctx, selected)
}

func doctorBuildDriverFor(ctx context.Context, selected string) doctorCheckResource {
	const code, name = "build_driver", "Build engine"
	if selected == BuildDriverKo {
		out, err := koProbe(ctx, "")
		if err != nil {
			return doctorCheckResource{
				Code: code, Name: name, Status: doctorStatusWarn,
				Message: fmt.Sprintf("build.driver is ko but it cannot be used: %v", err),
				Fix:     fmt.Sprintf("Install ko %s or newer and a Go toolchain on this host, or set build.driver back to buildkit and restart.", kodriver.MinVersion),
			}
		}
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: "Builds use ko for Go apps: " + strings.TrimSpace(out)}
	}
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
