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
	"time"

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

// stageCacheState prefers the additive cache_state and falls back to the older
// cache field only when an older server sent no cache_state.
func stageCacheState(s apiclient.DeployStage) string {
	if s.CacheState != "" {
		return s.CacheState
	}
	return s.Cache
}

func buildFinished(b apiclient.BuildResource) bool {
	return b.FinishedAt != nil || b.Status == "succeeded" || buildFailed(b.Status)
}

func buildFailed(status string) bool {
	return status == "failed" || status == "canceled" || status == "refused"
}

// runBuildsLogs implements "builds logs <id> [-f] [--stage NAME]". It resolves
// the owning app from the build, then reuses the deploy log clients.
func runBuildsLogs(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var follow bool
	var stage, pollStr string
	c, code, ok := parseBuildsCall(prog, "builds logs", args, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&follow, "follow", false, "stream the build log live until it finishes or Ctrl+C")
		fs.BoolVar(&follow, "f", false, "shorthand for --follow")
		fs.StringVar(&pollStr, "poll-interval", "2s", "with --follow, how often to check whether the build finished")
		fs.StringVar(&stage, "stage", "", "print only this stage's log (source, detect, install, build, export, push)")
	})
	if !ok {
		return code
	}
	poll, perr := parseDurationOrZero(pollStr)
	if perr != nil || poll <= 0 {
		return reportError(stdout, stderr, c.jsonO, newValidationError("--poll-interval must be a valid positive duration, got %q", pollStr))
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
	case follow && !buildFinished(b):
		rc = followBuildLogs(ctx, c.client, b.App, id, stage, poll, stdout, stderr, c.jsonO)
	case stage != "":
		rc = printBuildStage(ctx, c.client, b.App, id, stage, stdout, stderr, c.jsonO)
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
	if err != nil || len(stages.Stages) == 0 || (stages.Capabilities != nil && !stages.Capabilities.StageEvents) {
		return runAppsDeploysLogsStored(client, app, id, stdout, stderr, jsonOut)
	}
	for _, s := range stages.Stages {
		if !jsonOut {
			_, _ = fmt.Fprintf(stdout, "== %s (%s, cache %s)\n", s.Stage, s.Status, buildCacheLabel(stageCacheState(s)))
		}
		if rc := streamBuildStage(ctx, client, app, id, s.Stage, s.Stage, true, stdout, stderr, jsonOut); rc != exitOK {
			return rc
		}
	}
	return exitOK
}

// printBuildStage prints one stage of a finished build with the same header and
// prefix as the full log, and says so when the stage recorded no lines.
func printBuildStage(ctx context.Context, client *Client, app, id, stage string, stdout, stderr io.Writer, jsonOut bool) int {
	stages, err := client.GetDeployStages(ctx, app, id)
	if err != nil || (stages.Capabilities != nil && !stages.Capabilities.StageEvents) {
		return streamBuildStage(ctx, client, app, id, stage, "", true, stdout, stderr, jsonOut)
	}
	for _, s := range stages.Stages {
		if s.Stage != stage {
			continue
		}
		cw := &countingWriter{w: stdout}
		if !jsonOut {
			_, _ = fmt.Fprintf(stdout, "== %s (%s, cache %s)\n", s.Stage, s.Status, buildCacheLabel(stageCacheState(s)))
		}
		rc := streamBuildStage(ctx, client, app, id, stage, stage, true, cw, stderr, jsonOut)
		if rc == exitOK && cw.n == 0 && !jsonOut {
			_, _ = fmt.Fprintf(stdout, "no lines for stage %s\n", stage)
		}
		return rc
	}
	return streamBuildStage(ctx, client, app, id, stage, "", true, stdout, stderr, jsonOut)
}

type countingWriter struct {
	w io.Writer
	n int
}

func (c *countingWriter) Write(p []byte) (int, error) {
	c.n += len(p)
	return c.w.Write(p)
}

// followBuildLogs tails a running build. The log stream never ends on its own
// (the server holds it open), so the build status is polled and ends the tail.
func followBuildLogs(ctx context.Context, client *Client, app, id, stage string, poll time.Duration, stdout, stderr io.Writer, jsonOut bool) int {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		t := time.NewTicker(poll)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if b, err := client.GetBuild(ctx, id); err == nil && buildFinished(b) {
					cancel()
					return
				}
			}
		}
	}()
	if stage != "" {
		return streamBuildStage(ctx, client, app, id, stage, "", false, stdout, stderr, jsonOut)
	}
	// The live stream entries carry no stage tag, so lines keep the stream prefix.
	err := client.StreamDeployLog(ctx, app, id, func(e logStreamEntry) error {
		if jsonOut {
			return writeJSONLine(stdout, e)
		}
		_, err := fmt.Fprintf(stdout, "%s %s\n", e.Stream, safeLogText(e.Line))
		return err
	})
	if err != nil && !errors.Is(err, context.Canceled) {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("stream build log %s: %w", id, err))
	}
	return exitOK
}

// streamBuildStage reads one stage. once asks the server to close after the
// lines so far, which is what a finished build needs to exit.
func streamBuildStage(ctx context.Context, client *Client, app, id, stage, prefix string, once bool, stdout, stderr io.Writer, jsonOut bool) int {
	stream := client.StreamDeployStageLog
	if once {
		stream = client.StreamDeployStageLogOnce
	}
	err := stream(ctx, app, id, stage, func(e apiclient.LogStreamEntry) error {
		if jsonOut {
			return writeJSONLine(stdout, e)
		}
		if prefix != "" {
			_, err := fmt.Fprintf(stdout, "[%s] %s\n", prefix, safeLogText(e.Line))
			return err
		}
		_, err := fmt.Fprintln(stdout, safeLogText(e.Line))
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
