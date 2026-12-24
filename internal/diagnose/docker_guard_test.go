package diagnose

import "testing"

func TestDockerListUnreachableSeesTheSocketGuard(t *testing.T) {
	if !DockerListUnreachable(`list containers on "": error response from daemon: docker guard: upstream docker daemon unreachable`) {
		t.Error("guard answer not recognised")
	}
}
