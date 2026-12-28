package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
	"time"
)

// runNodesKernelEvents implements "nodes kernel-events".
func runNodesKernelEvents(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: b20410d31de0
	const label = "nodes kernel-events"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s nodes kernel-events [node-id] [flags]\n\nShows OOM kills, disk errors and read-only remounts from the kernel log.\nWithout a node id it reads the control plane server.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	var nodeID string
	if len(args) > 0 && args[0] != "" && args[0][0] != '-' {
		nodeID, args = args[0], args[1:]
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.GetKernelEvents(context.Background(), nodeID)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		if !res.Available {
			_, _ = fmt.Fprintln(stdout, res.Reason)
			return
		}
		if len(res.Events) == 0 {
			_, _ = fmt.Fprintf(stdout, "no kernel faults since %s\n", res.Since.Format(time.RFC3339))
			return
		}
		tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "TIME\tFAULT\tAFFECTED\tCOUNT")
		for _, e := range res.Events {
			affected := e.Device
			for _, v := range []string{e.App, e.Container, e.Process} {
				if affected == "" {
					affected = v
				}
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%d\n", e.At.Format(time.RFC3339), e.Kind, affected, e.Count)
		}
		_ = tw.Flush()
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
