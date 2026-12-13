package main

import (
	"context"
	"fmt"
	"io"
)

func runAppsEnvironmentsLadder(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 4b7b0a7faf47
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps environments ladder", "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsEnvironmentsLadderUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	projectID, ok := requireOneArg(fs, stderr, prog, "apps environments ladder", "project id")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.CreateEnvironmentLadder(context.Background(), projectID)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("create environment ladder for project %q: %w", projectID, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		for _, e := range res.Created {
			_, _ = fmt.Fprintf(stdout, "created %s (id %s, protected %t)\n", e.Name, e.ID, e.Protected)
		}
		for _, e := range res.Existing {
			_, _ = fmt.Fprintf(stdout, "kept %s (id %s)\n", e.Name, e.ID)
		}
	})
}

func appsEnvironmentsLadderUsage(prog string) string {
	return fmt.Sprintf(`Usage: %s apps environments ladder [flags] <project id>

Creates dev, staging and production for a project, in that promotion order.
Production is protected, so promoting into it waits for approval. Names the
project already has are kept. Then "%s apps promote <app> --to next" moves the
image one step along the ladder.
`, prog, prog)
}
