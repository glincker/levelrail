package main

import (
	"context"
	"fmt"
	"io"
)

// runSystemEndpoints lists the well known URLs of the control plane.
func runSystemEndpoints(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: da01b7e225f6
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "system endpoints", "print the endpoints as JSON", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s system endpoints\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	rows, err := client.GetSystemEndpoints(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("system endpoints: %w", err))
	}
	return finishRender(stdout, stderr, of, rows, func() {
		for _, e := range rows {
			_, _ = fmt.Fprintf(stdout, "%-8s %-4s %s  (%s, %s)\n", e.Name, e.Method, e.URL, e.Auth, e.Use)
		}
	})
}
