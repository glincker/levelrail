package main

import (
	"context"
	"fmt"
	"io"
)

// runNodesGPUMetrics implements "nodes gpu-metrics".
func runNodesGPUMetrics(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 1e9b5493e238
	const label = "nodes gpu-metrics"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s nodes gpu-metrics <node-id> [flags]\n\nShows GPU utilisation, memory, temperature and which containers hold GPU memory.\n\nFlags:\n", prog))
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
	res, err := client.GetNodeGPUMetrics(context.Background(), args[0])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	return writeResult(stdout, stderr, of, res, func() {
		if !res.Available {
			_, _ = fmt.Fprintln(stdout, "no GPU readings for this server")
			return
		}
		for _, m := range res.Metrics {
			state := ""
			if m.Warn {
				state = " (warn)"
			}
			_, _ = fmt.Fprintf(stdout, "%s: %.0f%s\n", m.Metric, m.Latest, state)
		}
		for _, p := range res.Processes {
			_, _ = fmt.Fprintf(stdout, "  %s  %.0f MiB\n", p.Container, p.VRAMMiB)
		}
	})
}
