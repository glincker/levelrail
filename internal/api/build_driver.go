package api

import (
	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// KeyBuildDriver selects the build engine the control plane uses for its own builds.
const (
	KeyBuildDriver = "build.driver"

	envBuildDriver = "APP_BUILD_DRIVER"

	// BuildDriverBuildah names the Buildah engine, the only other value besides the default.
	BuildDriverBuildah = "buildah"
)

// Registered here so internal/build does not depend on the settings package.
func init() {
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeyBuildDriver, Category: runtimesettings.CategoryDeploys, Kind: runtimesettings.KindString,
		Default: build.DriverBuildKit, Env: envBuildDriver, Apply: runtimesettings.ApplyRestart,
		AllowedStrings: []string{build.DriverBuildKit, BuildDriverBuildah},
		Title:          "Build engine",
		Description:    "Which engine runs Dockerfile builds on the control plane. buildkit is the default and needs a Docker engine. buildah runs the buildah binary instead, so a host with Podman or no Docker daemon can build; it needs buildah 1.24 or newer, and delivers the image by registry push or into a local Docker daemon. Railpack builds are not supported by buildah. Applies after a restart; the environment variable only seeds the default.",
	})
}
