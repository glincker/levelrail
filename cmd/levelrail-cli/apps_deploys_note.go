package main

import (
	"context"
	"fmt"
	"io"
)

// runAppsDeploysNote implements "apps deploys note <name> <deploy-id> <text>".
func runAppsDeploysNote(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: a80f25ec6592
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps deploys note", "print the deploy attempt as JSON to stdout and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps deploys note <name> <deploy-id> <text> [flags]\n\nSets a short one line note on a deploy. Empty text (\"\") removes it.\n\nFlags:\n", prog))

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "apps deploys note", "an app name, a deploy attempt id and the note text", 3)
	if !ok {
		return exitUsage
	}
	name, deployID, text := rest[0], rest[1], rest[2]

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	attempt, err := client.SetDeployNote(context.Background(), name, deployID, text)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("note deploy %q of app %q: %w", deployID, name, err))
	}
	return writeResult(stdout, stderr, of, attempt, func() {
		if attempt.Note == "" {
			_, _ = fmt.Fprintf(stdout, "deploy %s of app %q has no note\n", attempt.ID, name)
			return
		}
		_, _ = fmt.Fprintf(stdout, "deploy %s of app %q note: %s\n", attempt.ID, name, attempt.Note)
	})
}
