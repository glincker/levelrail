package main

import (
	"context"
	"fmt"
	"io"
	"strings"
)

// runNodesThreats implements "nodes threats".
func runNodesThreats(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: d92ae9bc24a1
	const label = "nodes threats"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	stop := fs.String("stop", "", "stop a flagged container by id")
	isolate := fs.String("isolate", "", "disconnect a flagged container from its networks by id")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s nodes threats <node-id> [flags]\n\nLists processes that look like a crypto miner or an intruder.\n\nFlags:\n", prog)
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
	for action, id := range map[string]string{"stop": *stop, "isolate": *isolate} {
		if id == "" {
			continue
		}
		if err := client.ActOnNodeThreat(ctx, args[0], id, action); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %s: %w", label, action, err))
		}
	}
	res, err := client.ListNodeThreats(ctx, args[0])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		switch {
		case !res.Supported:
			_, _ = fmt.Fprintln(stdout, "scanning works on the control plane server only")
		case len(res.Threats) == 0:
			_, _ = fmt.Fprintln(stdout, "no suspicious processes")
		}
		for _, t := range res.Threats {
			_, _ = fmt.Fprintf(stdout, "%s (pid %d, %.0f%% CPU): %s %s\n", t.Name, t.PID, t.CPUPercent, strings.Join(t.Reasons, ", "), t.ContainerID)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
