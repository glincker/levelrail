package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runAppsProcesses(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 20c66df2f47a
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps processes", "print the processes as JSON to stdout and nothing else", stderr)
	scale := fs.String("scale", "", "set a worker's replica count, as name=count")
	retry := fs.Bool("retry-release", false, "run a failed release command again for the current image")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps processes <name> [flags]\n\nShows an app's web, worker and release processes (app.yaml's processes:\nblock) with running/wanted counts. A later deploy of that block sets replica counts again.\n\nFlags:\n", prog))
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps processes", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	ctx := context.Background()
	if *scale != "" {
		proc, raw, found := strings.Cut(*scale, "=")
		n, err := strconv.Atoi(raw)
		if !found || proc == "" || err != nil || n < 0 {
			_, _ = fmt.Fprintf(stderr, "%s apps processes: --scale wants name=count\n", prog)
			return exitUsage
		}
		if err := client.ScaleAppProcess(ctx, name, proc, n); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("scale %q of %q: %w", proc, name, err))
		}
	}
	if *retry {
		if err := client.RetryAppRelease(ctx, name); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("retry release of %q: %w", name, err))
		}
	}
	out, err := client.GetAppProcesses(ctx, name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get processes of %q: %w", name, err))
	}
	// Best effort: the process list stands on its own if hook runs cannot be read.
	hooks, _ := client.GetAppHookRuns(ctx, name)
	return writeResult(stdout, stderr, of, out, func() {
		if *retry {
			_, _ = fmt.Fprintf(stdout, "retry requested for %s: the release command runs again on the next deploy pass\n", name)
		}
		for _, p := range out.Processes {
			count := strconv.Itoa(p.Replicas)
			if p.Running != nil {
				count = fmt.Sprintf("%d/%d", *p.Running, p.Replicas)
			}
			_, _ = fmt.Fprintf(stdout, "%-24s %7s  %s\n", p.Name, count, strings.Join(p.Command, " "))
		}
		if out.Release != nil {
			_, _ = fmt.Fprintf(stdout, "release (%s): %s\n%s\n", out.Release.Status, strings.Join(out.Release.Command, " "), safeLogText(out.Release.Output))
		}
		for _, h := range []*apiclient.HookRunResource{hooks.PreDeploy, hooks.PostDeploy} {
			if h == nil {
				continue
			}
			status := "succeeded"
			if !h.Success {
				status = "failed"
				// A command that was cut off has no exit code.
				if h.ExitCode != 0 {
					status = fmt.Sprintf("failed, exit %d", h.ExitCode)
				}
			}
			_, _ = fmt.Fprintf(stdout, "%s hook (%s): %s\n", h.HookType, status, h.Command)
		}
	})
}
