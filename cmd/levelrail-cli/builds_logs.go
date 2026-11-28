package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/glincker/levelrail/internal/apiclient"
)

// buildCacheLabel keeps "unknown" distinct from a real miss: a stage with no
// cache vertices reports no state, which must never read as a miss.
func buildCacheLabel(state string) string {
	switch state {
	case "hit", "miss", "partial":
		return state
	}
	return "unknown"
}

func buildFailed(status string) bool {
	return status == "failed" || status == "canceled" || status == "refused"
}

// runBuildsLogs implements "builds logs <id> [-f] [--stage NAME]". It resolves
// the owning app from the build, then reuses the deploy log clients.
func runBuildsLogs(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var follow bool
	var stage string
	c, code, ok := parseBuildsCall(prog, "builds logs", args, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&follow, "follow", false, "stream the build log live until it finishes or Ctrl+C")
		fs.BoolVar(&follow, "f", false, "shorthand for --follow")
		fs.StringVar(&stage, "stage", "", "print only this stage's log (source, detect, install, build, export, push)")
	})
	if !ok {
		return code
	}
	if len(c.rest) != 1 {
		return usageError(stderr, prog, "builds logs takes one build ID")
	}
	id := c.rest[0]
	b, err := c.client.GetBuild(bg(), id)
	if err != nil {
		return reportError(stdout, stderr, c.jsonO, fmt.Errorf("builds logs: %w", err))
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var rc int
	switch {
	case stage != "":
		rc = streamBuildStage(ctx, c.client, b.App, id, stage, "", stdout, stderr, c.jsonO)
	case follow:
		rc = runAppsDeploysLogsFollow(c.client, b.App, id, stdout, stderr, c.jsonO)
	default:
		rc = printBuildLogs(ctx, c.client, b.App, id, stdout, stderr, c.jsonO)
	}
	if rc != exitOK {
		return rc
	}
	// Re-read so a build that just finished reports its final outcome.
	if final, err := c.client.GetBuild(bg(), id); err == nil {
		b = final
	}
	if buildFailed(b.Status) {
		_, _ = fmt.Fprintf(stderr, "build %s %s\n", id, b.Status)
		return exitDeployFailed
	}
	return exitOK
}

// printBuildLogs prints the stored log. With recorded stages each line gets a
// stage prefix; without any it falls back to the plain log, one row.
func printBuildLogs(ctx context.Context, client *Client, app, id string, stdout, stderr io.Writer, jsonOut bool) int {
	stages, err := client.GetDeployStages(ctx, app, id)
	if err != nil || len(stages.Stages) == 0 {
		return runAppsDeploysLogsStored(client, app, id, stdout, stderr, jsonOut)
	}
	for _, s := range stages.Stages {
		if !jsonOut {
			_, _ = fmt.Fprintf(stdout, "== %s (%s, cache %s)\n", s.Stage, s.Status, buildCacheLabel(s.Cache))
		}
		if rc := streamBuildStage(ctx, client, app, id, s.Stage, s.Stage, stdout, stderr, jsonOut); rc != exitOK {
			return rc
		}
	}
	return exitOK
}

func streamBuildStage(ctx context.Context, client *Client, app, id, stage, prefix string, stdout, stderr io.Writer, jsonOut bool) int {
	err := client.StreamDeployStageLog(ctx, app, id, stage, func(e apiclient.LogStreamEntry) error {
		if jsonOut {
			return writeJSONLine(stdout, e)
		}
		if prefix != "" {
			_, err := fmt.Fprintf(stdout, "[%s] %s\n", prefix, e.Line)
			return err
		}
		_, err := fmt.Fprintln(stdout, e.Line)
		return err
	})
	if err != nil && !errors.Is(err, context.Canceled) {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("stream stage %s of build %s: %w", stage, id, err))
	}
	return exitOK
}

// runAppsDeploysLogsStored is the non-follow half of "apps deploys logs".
func runAppsDeploysLogsStored(client *Client, app, id string, stdout, stderr io.Writer, jsonOut bool) int {
	data, err := client.DownloadDeployLog(bg(), app, id)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("download build log for %s/%s: %w", app, id, err))
	}
	_, _ = stdout.Write(data)
	return exitOK
}
