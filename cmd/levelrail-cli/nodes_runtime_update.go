package main

import (
	"context"
	"fmt"
	"io"
)

// runNodesRuntimeUpdate implements "nodes runtime-update".
func runNodesRuntimeUpdate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 5d4ee8f14533
	const label = "nodes runtime-update"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	confirm := fs.String("confirm", "", `type "docker" to back up databases and update the runtime`)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s nodes runtime-update <node-id> [--confirm docker] [flags]\n\nPreviews a Docker Engine update. With --confirm docker it starts it.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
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
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	res, err := client.GetRuntimeUpdate(ctx, args[0])
	if err == nil && *confirm != "" {
		err = client.StartRuntimeUpdate(ctx, args[0], *confirm, res.Fingerprint)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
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
			_, _ = fmt.Fprintln(stdout, "update started, follow it in the server's patch runs")
		} else {
			_, _ = fmt.Fprintln(stdout, "run again with --confirm docker to start")
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
