package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// printBackupTargetCheck writes one line per step and fails the command when a step failed.
func printBackupTargetCheck(res apiclient.BackupTargetCheck, err error, stdout, stderr io.Writer, jsonOut bool, of outputFlags) int {
	// ref: 800c72b54338
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("check backup target: %w", err))
	}
	code := writeResult(stdout, stderr, of, res, func() {
		for _, s := range res.Steps {
			_, _ = fmt.Fprintf(stdout, "%s: %s\n", s.Name, s.Status)
		}
		if res.OK {
			_, _ = fmt.Fprintln(stdout, "destination works, nothing was saved")
			return
		}
		_, _ = fmt.Fprintf(stdout, "destination does not work: %s\n", res.Message)
	})
	if code == exitOK && !res.OK {
		return exitCheckFailed
	}
	return code
}

func runBackupTargetsCheck(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return runBackupTargetsCreateOrCheck(context.Background(), true, prog, args, stdout, stderr, lookupEnv)
}
