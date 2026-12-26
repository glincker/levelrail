package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func appsVolumesWipeUsage(prog string) string {
	// ref: 08caf1f1d58e
	return fmt.Sprintf(`Usage:
  %[1]s apps volumes wipe <app> <volume> --yes [flags]

Permanently deletes every file in the volume. It cannot be undone; take a
backup or "apps volumes export" first. The app must be stopped, and you are
asked for your password (and authenticator code) at the terminal.
%[2]s`, prog, commonFlagsHelp)
}

func runAppsVolumesWipe(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps volumes wipe", "print the result as JSON to stdout and nothing else", stderr)
	yes := fs.Bool("yes", false, "confirm that the volume's data is deleted for good (required)")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsVolumesWipeUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "apps volumes wipe", "an app and a volume", 2)
	if !ok {
		return exitUsage
	}
	app, vol := rest[0], rest[1]
	_, _ = fmt.Fprintf(stderr, "All data in volume %q of app %q will be permanently deleted. This cannot be undone.\n", vol, app)
	if !*yes {
		return reportError(stdout, stderr, jsonOut, newValidationError("nothing was deleted: add --yes to wipe volume %q of app %q", vol, app))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := withStepUp(stderr, func(p *apiclient.StepUpProof) (apiclient.VolumeWipeResult, error) {
		return client.WipeAppVolume(context.Background(), app, vol, apiclient.VolumeWipeRequest{ConfirmName: vol, StepUp: p})
	})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("wipe volume %q of app %q: %w", vol, app, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		_, _ = fmt.Fprintf(stdout, "%s: volume %s wiped\n%s\n", res.App, res.Volume, res.Note)
	})
}
