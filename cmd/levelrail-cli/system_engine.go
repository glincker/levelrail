package main

import (
	"context"
	"fmt"
	"io"
)

// runSystemEngine prints which decision engine is in charge.
func runSystemEngine(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: b3b8b365c036
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "system engine", "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s system engine\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.GetCoreStatus(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("decision engine status: %w", err))
	}
	return finishRender(stdout, stderr, of, res, func() {
		_, _ = fmt.Fprintf(stdout, "engine: %s (mode %s)\n", res.Engine, res.Mode)
		if res.EngineVersion != "" {
			_, _ = fmt.Fprintf(stdout, "version: %s (contract %d.%d)\n", res.EngineVersion, res.ProtocolVersion, res.ProtocolMinor)
		}
		if res.LastError != "" {
			_, _ = fmt.Fprintf(stdout, "last error: %s\n", res.LastError)
		}
		if res.DeliveryError != "" {
			_, _ = fmt.Fprintf(stdout, "delivery: %s\n", res.DeliveryError)
		}
		for _, w := range res.Warnings {
			_, _ = fmt.Fprintf(stdout, "warning: %s\n", w)
		}
		for _, s := range res.Services {
			_, _ = fmt.Fprintf(stdout, "%s: %d by engine, %d fell back, %d refused\n", s.Name, s.ServedByEngine, s.FellBack, s.Refused)
		}
	})
}
