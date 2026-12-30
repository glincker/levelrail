package main

import (
	"flag"
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

var hubBlockerText = map[string]string{
	"slot":            "waiting for a build slot",
	"project_slot":    "waiting for a project build slot",
	"memory_pressure": "held by host memory pressure",
	"queue_paused":    "build queue is held",
	"freeze":          "freeze window",
	"approval":        "waiting for approval",
	"runner":          "waiting for a runner",
	"app_busy":        "behind this app's current deploy",
	"concurrency":     "behind another run in its concurrency group",
	"dependency":      "waiting for earlier jobs",
	"held":            "held",
	"node_offline":    "waiting for an offline server",
	"starting":        "starting",
}

// runHubQueue implements "hub queue": running and waiting work with each blocker, then the runners.
func runHubQueue(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: ed24f908f28d
	var q apiclient.HubQueueQuery
	c, code, ok := parseBuildsCall(prog, "hub queue", args, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&q.App, "app", "", "only work of this app")
		fs.StringVar(&q.Kind, "kind", "", "only build, deploy, pipeline_run or pipeline_job rows")
		fs.StringVar(&q.State, "state", "", "only running or waiting rows")
		fs.StringVar(&q.Blocker, "blocker", "", "only rows blocked on this, for example slot or approval")
		fs.StringVar(&q.Project, "project", "", "only apps of this project id")
	})
	if !ok {
		return code
	}
	res, err := c.client.GetHubQueue(bg(), q)
	if err != nil {
		return reportError(stdout, stderr, c.jsonO, fmt.Errorf("hub queue: %w", err))
	}
	return writeResult(stdout, stderr, c.of, res, func() { printHubQueue(prog, stdout, res) })
}

func printHubQueue(prog string, stdout io.Writer, q apiclient.HubQueue) {
	_, _ = fmt.Fprintf(stdout, "Running %d, waiting %d. Build queue %s, %d of %d slots in use.\n", q.Running, q.Waiting, q.QueueState, q.Slots.Used, q.Slots.Total)
	if len(q.Items) > 0 {
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "\nSTATE\tKIND\tAPP\tID\tAGE\tBLOCKER\tRUNNER")
		for _, it := range q.Items {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", it.State, it.Kind, it.App, hubQueueRef(it),
				time.Duration(it.AgeSeconds)*time.Second, hubQueueBlocker(it.Blocker), orDash(it.Runner))
		}
		_ = tw.Flush()
	}
	if len(q.Runners) > 0 {
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "\nRUNNER\tSTATUS\tSLOTS\tBUILDS WAITING\tPIPELINE JOBS\tPRESSURE")
		for _, r := range q.Runners {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%d/%d\t%d\t%d\t%s\n", r.Name, r.Status, r.SlotsUsed, r.SlotsTotal, r.BuildsWaiting, r.PipelineJobs, r.Pressure)
		}
		_ = tw.Flush()
	}
	if q.Truncated {
		_, _ = fmt.Fprintln(stdout, "\nMore unfinished work exists than is listed.")
	}
	for _, it := range q.Items {
		if it.CanCancel {
			_, _ = fmt.Fprintf(stdout, "\nCancel with: %[1]s apps deploys cancel <app> <deploy-id>, or %[1]s pipelines cancel <app> <run-id> [--job KEY]\n", prog)
			return
		}
	}
}

func hubQueueRef(it apiclient.HubQueueItem) string {
	switch {
	case it.DeployID != "":
		return it.DeployID
	case it.JobKey != "":
		return it.RunID + "/" + it.JobKey
	case it.RunID != "":
		return it.RunID
	}
	return "-"
}

func hubQueueBlocker(b *apiclient.HubBlocker) string {
	if b == nil {
		return "-"
	}
	text, ok := hubBlockerText[b.Code]
	if !ok {
		text = b.Code
	}
	if b.DeployID != "" {
		text += " (" + b.DeployID + ")"
	}
	if b.Until != nil {
		text += " until " + b.Until.Local().Format(time.RFC3339)
	}
	return text
}
