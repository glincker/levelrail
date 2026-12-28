package main

import (
	"context"
	"fmt"
	"io"
)

// runSystemMacReadiness implements "system mac-readiness".
func runSystemMacReadiness(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 4b7c75facc1e
	label := "system mac-readiness"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s system mac-readiness [flags]\n\nWhether the control plane Mac comes back on its own after a power cut.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	res, err := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv).GetMacReadiness(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		if !res.Applies {
			_, _ = fmt.Fprintln(stdout, "the control plane does not run on macOS")
		}
		for _, c := range res.Checks {
			_, _ = fmt.Fprintf(stdout, "%s %s: %s\n", c.Status, c.Name, c.Message)
			if c.Fix != "" {
				_, _ = fmt.Fprintf(stdout, "  fix: %s\n", c.Fix)
			}
		}
	})
}
