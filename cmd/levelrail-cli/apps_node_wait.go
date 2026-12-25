package main

import (
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// nodeWaitText says what a deploy to an offline server waits for and how to drop it.
func nodeWaitText(prog, app, deployID string, w apiclient.NodeWait) string {
	// ref: 3157e7d1c354
	return fmt.Sprintf("node %s is offline: deploy %s waits and runs when the node is back, until %s (cancel it with \"%s apps deploys cancel %s %s\")",
		w.Node, deployID, w.ExpiresAt.Local().Format(time.RFC1123), prog, app, deployID)
}

// reportNodeWait prints a deploy that waits for its server. Nothing was deployed, so a caller that
// asked to wait must not go green.
func reportNodeWait(prog, app, deployID string, w apiclient.NodeWait, wait bool, stdout, stderr io.Writer, of outputFlags, value any) int {
	if wait {
		_, _ = fmt.Fprintln(stderr, "not waiting: the app's node is offline")
	}
	code := writeScheduledTaskResult(stdout, stderr, of, value, func() {
		_, _ = fmt.Fprintln(stdout, nodeWaitText(prog, app, deployID, w))
	})
	if wait && code == exitOK {
		return exitDeployNotHealthy
	}
	return code
}
