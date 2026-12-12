package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runPITROplog dispatches "pitr oplog <verb> <database>".
func runPITROplog(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: cc25b8bf356c
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, pitrOplogUsage(prog))
		return exitUsage
	}
	verb := args[0]
	switch verb {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, pitrOplogUsage(prog))
		return exitOK
	case "enable", "disable", "status":
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown pitr oplog subcommand %q\n\n%s", prog, verb, pitrOplogUsage(prog))
		return exitUsage
	}

	command := "pitr oplog " + verb
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, command, "print the oplog capture state as JSON to stdout and nothing else", stderr)
	var target string
	var retention int
	if verb == "enable" {
		fs.StringVar(&target, "target", "", "backup target to ship to (default: the database backup target)")
		fs.IntVar(&retention, "retention-days", 0, "days to keep shipped oplog chunks (default: keep the current value)")
	}
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, pitrOplogUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, command, "database name")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	var res apiclient.OplogCaptureResource
	var err error
	switch verb {
	case "enable":
		res, err = client.EnableOplogCapture(context.Background(), name, target, retention)
	case "disable":
		res, err = client.DisableOplogCapture(context.Background(), name)
	default:
		res, err = client.GetOplogCapture(context.Background(), name)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s oplog capture for database %q: %w", verb, name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() { printOplogCapture(stdout, name, res) })
}

func printOplogCapture(w io.Writer, name string, res apiclient.OplogCaptureResource) {
	if !res.Enabled {
		_, _ = fmt.Fprintf(w, "oplog capture is off for database %q\n", name)
		return
	}
	_, _ = fmt.Fprintf(w, "oplog capture on since %s\n", res.EnabledAt)
	if res.Notice != "" {
		_, _ = fmt.Fprintf(w, "note: %s\n", res.Notice)
	}
	if res.RetentionDays > 0 {
		_, _ = fmt.Fprintf(w, "chunks kept for %d days\n", res.RetentionDays)
	}
	switch {
	case res.WindowError != "":
		_, _ = fmt.Fprintf(w, "captured range unavailable right now: %s\n", res.WindowError)
	case res.CapturedStart != "":
		_, _ = fmt.Fprintf(w, "captured without a gap: %s to %s\n", res.CapturedStart, res.CapturedEnd)
	default:
		_, _ = fmt.Fprintln(w, "nothing captured yet")
	}
	for _, g := range res.Gaps {
		_, _ = fmt.Fprintf(w, "GAP: history between %s and %s was not captured\n", g.From, g.To)
	}
	if res.Shipping != nil && res.Shipping.LastError != "" {
		_, _ = fmt.Fprintf(w, "capture FAILING since %s: %s\n", res.Shipping.LastAttemptAt, res.Shipping.LastError)
	}
	if res.RestoreAvailable {
		_, _ = fmt.Fprintf(w, "restore into a new database with: pitr restore %s --base-backup BACKUP_ID --target-time TIME --restore-as NEW\n", name)
	}
}

func pitrOplogUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s pitr oplog enable <database> [--target ID] [--retention-days N] [flags]
  %[1]s pitr oplog disable <database> [flags]
  %[1]s pitr oplog status <database> [flags]

Ships the oplog of a managed MongoDB database to a backup target and reports
the captured range and any gaps. "pitr restore" with --restore-as replays it
onto a backup into a new database.
Chunks older than the retention are deleted and the captured range follows; run
enable again to change it. An idle database ships nothing, so the range ends at
its last write.

Enabling or disabling restarts the database. While on, it runs as a one member
replica set; clients outside the server should connect with directConnection=true.
`, prog)
}
