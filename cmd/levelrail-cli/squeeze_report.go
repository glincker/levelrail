package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runSqueezeReport(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 1d938f407931
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes reclaimable", "print the report as JSON to stdout and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s nodes reclaimable [flags]\n\nShows which idle apps on this server could give memory back, and at most how\nmuch. It is a dry run: nothing is paused or reclaimed.\n\nFlags:\n", prog))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	report, err := client.GetSqueezeReport(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get reclaimable report: %w", err))
	}
	return writeResult(stdout, stderr, of, report, func() { printSqueezeReport(stdout, report) })
}

func printSqueezeReport(out io.Writer, r apiclient.SqueezeReport) {
	if r.Blocked != "" {
		_, _ = fmt.Fprintf(out, "Nothing can be reclaimed: %s\n", r.Blocked)
		return
	}
	_, _ = fmt.Fprintf(out, "Dry run. Up to %s could be reclaimed (host state %s).\n", humanBytes(r.ExpectedBytes), r.HostState)
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "APP\tMEMORY\tUP TO\tNOTE")
	for _, c := range r.Candidates {
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\tidle\n", c.App, humanBytes(c.MemoryBytes), humanBytes(c.ExpectedBytes))
	}
	for _, s := range r.Skipped {
		_, _ = fmt.Fprintf(w, "%s\t-\t-\tskipped: %s\n", s.App, s.Reason)
	}
	_ = w.Flush()
}
