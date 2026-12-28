package diagnose

import (
	"strings"
	"testing"
)

func TestDockerListUnreachableSeesTheSocketGuard(t *testing.T) {
	if !DockerListUnreachable(`list containers on "": error response from daemon: docker guard: upstream docker daemon unreachable`) {
		t.Error("guard answer not recognised")
	}
}

func TestDockerUnreachableNeedsADockerTarget(t *testing.T) {
	for line, want := range map[string]bool{
		"dial tcp 10.0.0.5:5432: connect: connection refused":                               false,
		"dial unix /var/run/postgresql/.s.pgsql.5432: connect: no such file":                false,
		"dial unix /var/run/docker.sock: connect: connection refused":                       true,
		"dial tcp 10.0.0.5:2376: connect: connection refused":                               true,
		"cannot connect to the docker daemon at unix:///var/run/docker.sock":                true,
		"failed to connect to the docker api at tcp://node:2375: lookup node: no such host": true,
	} {
		got := Diagnose(Input{RecentLogLines: []string{line}}).Explanation
		if strings.HasPrefix(got, "Docker is not reachable") != want {
			t.Errorf("%q: explanation = %q, want docker blamed %v", line, got, want)
		}
	}
}
