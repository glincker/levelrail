package main

import (
	"context"
	"fmt"
	"io"
)

// runSystemModeSuggestion prints the server's guess of where it runs.
func runSystemModeSuggestion(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: c03d63d84d26
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "system mode-suggestion", "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s system mode-suggestion\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.GetModeSuggestion(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("mode suggestion: %w", err))
	}
	return finishRender(stdout, stderr, of, res, func() {
		if res.Mode == nil {
			_, _ = fmt.Fprintf(stdout, "no suggestion: %s\n", res.Reason)
			return
		}
		_, _ = fmt.Fprintf(stdout, "%s (%s confidence): %s\nConfirm or change it in the dashboard.\n", *res.Mode, res.Confidence, res.Reason)
	})
}
