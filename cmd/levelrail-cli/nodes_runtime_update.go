package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runNodesRuntimeUpdate implements "nodes runtime-update".
func runNodesRuntimeUpdate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 5d4ee8f14533
	const label = "nodes runtime-update"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	confirm := fs.String("confirm", "", `type "docker" to back up databases and update the runtime`)
	waitP, timeoutP := opWaitFlags(fs, "update")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s nodes runtime-update <node-id> [--confirm docker [--wait]] [flags]\n\nPreviews a Docker Engine update. With --confirm docker it starts it.\n\nFlags:\n", prog))
	if len(args) == 0 || args[0] == "" || args[0][0] == '-' {
		if fs.Parse(args) == nil {
			fs.Usage()
		}
		return exitUsage
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	waitTimeout, terr := opWaitLimit(waitP, timeoutP)
	if terr != nil {
		return reportError(stdout, stderr, jsonOut, terr)
	}
	if *waitP && *confirm == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--wait needs --confirm docker"))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	res, err := client.GetRuntimeUpdate(ctx, args[0])
	var before []apiclient.NodePatchRun
	if err == nil && *waitP {
		before, err = client.ListNodePatchRuns(ctx, args[0])
	}
	if err == nil && *confirm != "" {
		err = client.StartRuntimeUpdate(ctx, args[0], *confirm, res.Fingerprint)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	if *waitP {
		return waitRuntimeUpdate(prog, client, args[0], before, waitTimeout, stdout, stderr, of)
	}
	return writeResult(stdout, stderr, of, res, func() {
		if !res.Supported {
			_, _ = fmt.Fprintln(stdout, res.Reason)
			return
		}
		for _, c := range res.Checks {
			_, _ = fmt.Fprintf(stdout, "%-6s %s\n", c.Status, c.Message)
		}
		if len(res.Packages) == 0 {
			_, _ = fmt.Fprintln(stdout, "the container runtime is up to date")
			return
		}
		for _, p := range res.Packages {
			_, _ = fmt.Fprintf(stdout, "%s %s -> %s\n", p.Name, p.CurrentVersion, p.NewVersion)
		}
		if *confirm != "" {
			_, _ = fmt.Fprintf(stdout, "update started, follow it with: %s nodes patch runs %s\n", prog, args[0])
		} else {
			_, _ = fmt.Fprintln(stdout, "run again with --confirm docker to start")
		}
	})
}

// waitRuntimeUpdate follows the patch run the update created: the newest one not in before.
func waitRuntimeUpdate(prog string, client *Client, node string, before []apiclient.NodePatchRun, timeout time.Duration, stdout, stderr io.Writer, of outputFlags) int {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	check := prog + " nodes patch runs " + node
	list := func() ([]apiclient.NodePatchRun, error) { return client.ListNodePatchRuns(ctx, node) }
	runs, err := list()
	var run apiclient.NodePatchRun
	for _, r := range runs {
		known := slices.ContainsFunc(before, func(b apiclient.NodePatchRun) bool { return b.ID == r.ID })
		if !known && (run.ID == "" || r.StartedAt.After(run.StartedAt)) {
			run = r
		}
	}
	if err != nil || run.ID == "" {
		_, _ = fmt.Fprintf(stderr, "%s: the update started but its patch run could not be read; check: %s\n", prog, check)
		return exitCheckFailed
	}
	run = waitPatchRun(list, run, func() {
		select {
		case <-ctx.Done():
		case <-time.After(patchWaitPoll):
		}
	})
	if code := renderPatchResult(stdout, stderr, of, run, func() { _, _ = fmt.Fprint(stdout, formatPatchRun(run)) }); code != exitOK {
		return code
	}
	switch {
	case run.Status == "failed" || run.Status == "timed_out":
		return exitDeployFailed
	case ctx.Err() != nil:
		_, _ = fmt.Fprintf(stderr, "%s: timed out after %s; check: %s\n", prog, timeout, check)
		return exitDeployTimeout
	case run.Status == patchStatusUnknown:
		_, _ = fmt.Fprintf(stderr, "%s: lost track of patch run %s; check: %s\n", prog, run.ID, check)
		return exitCheckFailed
	}
	return exitOK
}
