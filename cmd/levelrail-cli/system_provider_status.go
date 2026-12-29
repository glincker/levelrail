package main

import (
	"context"
	"fmt"
	"io"
)

// runSystemProviderStatus implements "system provider-status".
func runSystemProviderStatus(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 7a09a51b93a0
	const label = "system provider-status"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s system provider-status [flags]\n\nShows the public status of the providers you have connected.\n\nFlags:\n", prog))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.GetProviderStatus(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	return writeResult(stdout, stderr, of, res, func() {
		if !res.Enabled {
			_, _ = fmt.Fprintln(stdout, "provider status is off")
		}
		for _, p := range res.Providers {
			_, _ = fmt.Fprintf(stdout, "%s  %s  %s\n", p.Provider, p.Indicator, p.Description)
		}
	})
}
