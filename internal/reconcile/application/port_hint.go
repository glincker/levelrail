package application

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
)

// portFailureHint names the probed port and what the container really
// listens on, so a readiness timeout reads as a port problem, not a bare
// probe error. Empty when the sockets cannot be read or the port is bound.
func portFailureHint(ctx context.Context, rt docker.Runtime, id string, configured int) string {
	// ref: 57c87c2fa1e2
	if configured <= 0 {
		return ""
	}
	ports, ok := containerListeningPorts(ctx, rt, id)
	if !ok || slices.Contains(ports, configured) {
		return ""
	}
	if len(ports) == 0 {
		return fmt.Sprintf("nothing is listening on the configured port %d: make the app bind 0.0.0.0:%d, or set the app port to the one it uses", configured, configured)
	}
	slices.Sort(ports)
	names := make([]string, len(ports))
	for i, p := range ports {
		names[i] = strconv.Itoa(p)
	}
	return fmt.Sprintf("the app listens on port %s but the configured port is %d: set the app port to the right one and redeploy", strings.Join(names, ", "), configured)
}
