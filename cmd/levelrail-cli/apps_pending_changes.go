package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAppsPendingChanges implements "apps pending-changes": every app waiting for a restart.
func runAppsPendingChanges(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: c36eccc49337
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps pending-changes", "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps pending-changes [flags]\n\nLists the apps you can deploy that wait for a restart to use saved changes.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "%s: apps pending-changes takes no app name, use: %s apps inspect <app> pending-changes\n", prog, prog)
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.ListFleetPendingChanges(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list pending changes: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		if len(res.Apps) == 0 {
			_, _ = fmt.Fprintln(stdout, "no app has pending changes")
			return
		}
		for _, a := range res.Apps {
			_, _ = fmt.Fprintf(stdout, "%s: %s\n", a.Name, describePendingChanges(apiclient.PendingChanges{Changes: a.Changes}))
			if a.SkipReason != "" {
				_, _ = fmt.Fprintf(stdout, "  apply --all skips it: %s\n", a.SkipReason)
			}
		}
		_, _ = fmt.Fprintf(stdout, "apply them: %s apps apply --all\n", prog)
	})
}
