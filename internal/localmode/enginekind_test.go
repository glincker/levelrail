package localmode

import (
	"testing"

	"github.com/glincker/levelrail/internal/docker"
)

func TestEngineKind(t *testing.T) {
	for sock, want := range map[string]docker.RuntimeKind{
		"unix:///Users/x/.colima/default/docker.sock": docker.RuntimeKindColima,
		"unix:///Users/x/.docker/run/docker.sock":     docker.RuntimeKindDockerDesktop,
		"unix:///var/run/docker.sock":                 docker.RuntimeKindUnknown,
	} {
		if got := EngineKind(sock); got != want {
			t.Errorf("%s: %s", sock, got)
		}
	}
}
