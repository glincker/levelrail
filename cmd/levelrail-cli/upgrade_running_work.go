package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

const runningWorkCode = "running_work"

// startWhenIdle asks the server to start the upgrade itself once nothing is running.
func startWhenIdle(ctx context.Context, client *Client, target string, acked []string, jsonOut bool, of outputFlags, stdout, stderr io.Writer) int {
	// ref: cae134ae0a8b
	// Naming the version is the same confirmation an immediate upgrade takes, major jumps included.
	sc, err := client.CreateUpgradeSchedule(ctx, apiclient.UpgradeScheduleRequest{Target: target, Ack: acked, AcknowledgeMajor: true, WhenIdle: true})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("upgrade when idle: %w", err))
	}
	return renderUpgradeResult(stdout, stderr, of, sc, func() {
		_, _ = fmt.Fprintf(stdout, "upgrade to %s starts by itself when nothing is running; it gives up at %s without upgrading\nshow: upgrade schedule show   cancel: upgrade schedule cancel\n", sc.TargetVersion, sc.RetryUntil)
	})
}

func printRunningWork(out io.Writer, w apiclient.RunningWork) {
	for _, i := range w.Items {
		verb := "would be cut off"
		if i.Resumes {
			verb = "goes on after the restart"
		}
		_, _ = fmt.Fprintf(out, "%s of %s %s, started %s: %s\n", strings.ReplaceAll(i.Kind, "_", " "), i.ResourceType, i.Name, i.StartedAt, verb)
	}
	if w.Hidden > 0 {
		_, _ = fmt.Fprintf(out, "%d more on resources you may not see: would be cut off\n", w.Hidden)
	}
}

func heldByRunningWork(p updatePreflight) bool {
	for _, c := range p.Checks {
		if c.Code == runningWorkCode && c.Status == "fail" {
			return true
		}
	}
	return false
}
