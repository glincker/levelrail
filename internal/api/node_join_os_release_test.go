package api

import (
	"context"
	"strings"
	"testing"
)

// Hosts without /etc/os-release must still be able to run the join command.
func TestJoinCommandsMountOSReleaseOnlyWhenPresent(t *testing.T) {
	rt, _ := newTestRouter(t)
	cmds := rt.buildJoinCommands(context.Background(), "cp:9443", "tok", "fp", "n1", false, joinDomain{})
	const guarded = `$(test -f /etc/os-release && echo "-v /etc/os-release:/host/etc/os-release:ro")`
	for kind, c := range map[string]string{"docker": cmds.Docker, "podman": cmds.Podman} {
		if !strings.Contains(c, guarded) || strings.Count(c, "-v /etc/os-release") != 1 {
			t.Errorf("%s mounts os-release unconditionally: %s", kind, c)
		}
	}
}
