package main

import (
	"context"
	"fmt"
	"io"
)

func runAppsInstances(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 244dbda02f97
	if len(args) == 0 || args[0] != "restart" {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps instances restart <name> <id> [flags]\n", prog)
		return exitUsage
	}
	return runAppsInstancesRestart(prog, args[1:], stdout, stderr, lookupEnv)
}

func runAppsInstancesRestart(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps instances restart", "print the restarted instance as JSON to stdout and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %[1]s apps instances restart <name> <id> [flags]\n\nStops and starts one running instance, leaving the others alone. The id is\nthe one \"%[1]s apps containers <name>\" prints. Needs the same permission as\nrestarting the app.\n\nFlags:\n", prog))

	client, name, id, jsonOut, of, exitCode, ok := parseTwoArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, twoArgCmd{prog, "apps instances restart", "app name and instance id"}, lookupEnv)
	if !ok {
		return exitCode
	}

	res, err := client.RestartAppContainer(context.Background(), name, id)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("restart instance %q of app %q: %w", id, name, err))
	}
	return writeResult(stdout, stderr, of, res, func() {
		_, _ = fmt.Fprintf(stdout, "restarted %s of %s\n", res.Name, name)
	})
}
