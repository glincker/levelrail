package main

import (
	"context"
	"fmt"
	"io"
)

// runBackupsRestoreReport implements "backups restore-report <database> <restore-id>".
func runBackupsRestoreReport(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: babb97ee0c6a
	const label = "backups restore-report"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the report as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage: %s backups restore-report <database> <restore-id> [flags]\n\nShow the verification of one restore run: checksum state, table and row probe, duration and verdict.\n", prog)
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, label, "<database> <restore-id>", 2)
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	report, err := client.GetRestoreVerification(context.Background(), rest[0], rest[1])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get restore report: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, report, func() { printRestoreReport(stdout, report) })
}

func printRestoreReport(out io.Writer, r restoreVerificationResource) {
	_, _ = fmt.Fprintf(out, "restore:   %s\nverdict:   %s\nreason:    %s\nchecksum:  %s\n", r.RestoreID, r.Verdict, r.Reason, r.ChecksumState)
	if r.TableCount < 0 {
		_, _ = fmt.Fprintln(out, "tables:    not probed")
	} else {
		_, _ = fmt.Fprintf(out, "tables:    %d (about %d rows)\n", r.TableCount, r.RowEstimate)
	}
	_, _ = fmt.Fprintf(out, "duration:  %d ms\nchecked:   %s\n", r.DurationMS, r.CreatedAt)
}
