package api

import (
	"os"

	"github.com/glincker/levelrail/internal/dockerguard"
	"github.com/glincker/levelrail/internal/nodepreflight"
)

// Install kinds the public sign-in page may learn, nothing more specific.
const (
	installKindHost      = "host"
	installKindContainer = "container"
	installKindSynology  = "synology"
)

// installKindInContainer and installKindReadFile are replaced in tests.
var (
	installKindInContainer = dockerguard.RunningInContainer
	installKindReadFile    = os.ReadFile
)

func installKind() string {
	if !installKindInContainer() {
		return installKindHost
	}
	if nodepreflight.DetectHostPlatform(installKindReadFile, "").Kind == nodepreflight.PlatformSynology {
		return installKindSynology
	}
	return installKindContainer
}
