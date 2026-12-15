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

// runBackupsRestoreVerify implements "backups restore-verify <database> <restore-id>".
func runBackupsRestoreVerify(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	const label = "backups restore-verify"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage: %s backups restore-verify <database> <restore-id> [flags]\n\nRe-run the verification of a finished restore. Read the new report with backups restore-report.\n", prog)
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
	res, err := client.VerifyRestore(context.Background(), rest[0], rest[1])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("verify restore: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		_, _ = fmt.Fprintf(stdout, "verification of %s started\n", res.RestoreID)
	})
}

// runBackupsVolumeRestoreReport implements "backups volume-restore-report <app> <volume> <restore-id>".
func runBackupsVolumeRestoreReport(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	const label = "backups volume-restore-report"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the report as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage: %s backups volume-restore-report <app> <volume> <restore-id> [flags]\n\nShow the report of one volume restore run: verdict, file count and bytes.\n", prog)
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, label, "<app> <volume> <restore-id>", 3)
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	report, err := client.GetVolumeRestoreVerification(context.Background(), rest[0], rest[1], rest[2])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get volume restore report: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, report, func() { printVolumeRestoreReport(stdout, report) })
}

func printVolumeRestoreReport(out io.Writer, r volumeRestoreVerificationResource) {
	_, _ = fmt.Fprintf(out, "restore:   %s\nverdict:   %s\nreason:    %s\n", r.RestoreID, r.Verdict, r.Reason)
	if r.NotInspected {
		_, _ = fmt.Fprintln(out, "files:     not inspected")
	} else {
		_, _ = fmt.Fprintf(out, "files:     %d (%d bytes)\n", r.FileCount, r.TotalBytes)
	}
	_, _ = fmt.Fprintf(out, "duration:  %d ms\nchecked:   %s\n", r.DurationMS, r.CreatedAt)
}
