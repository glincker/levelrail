package localmode

import (
	"strings"

	"github.com/glincker/levelrail/internal/docker"
)

// EngineKind names the engine from its socket path, for the resize advice.
func EngineKind(sock string) docker.RuntimeKind {
	// ref: be416e26352c
	for _, k := range []struct {
		sign string
		kind docker.RuntimeKind
	}{
		{"podman", docker.RuntimeKindPodman},
		{"/.colima/", docker.RuntimeKindColima},
		{"/.lima/", docker.RuntimeKindLima},
		{"/.orbstack/", docker.RuntimeKindOrbStack},
		{"/.rd/", docker.RuntimeKindRancherDesktop},
		{"/.docker/", docker.RuntimeKindDockerDesktop},
	} {
		if strings.Contains(strings.ToLower(sock), k.sign) {
			return k.kind
		}
	}
	return docker.RuntimeKindUnknown
}
