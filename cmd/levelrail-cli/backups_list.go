package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/humanfmt"
)

// runBackupsList implements "backups list <database>": read-only, gated by AbilityRead.
func runBackupsList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "backups list", "print backup history as a JSON array to stdout and nothing else", stderr)
	var beforeFlag string
	var limitFlag int
	fs.IntVar(&limitFlag, "limit", 0, "max attempts to return (default: server default)")
	// Limit stays server-side with --before paging; status and sort apply client-side.
	lo := &listOpts{}
	fs.StringVar(&lo.status, "status", "", "only attempts whose status matches (case-insensitive)")
	fs.StringVar(&lo.sort, "sort", "", "sort by a field; prefix with - for descending (started, finished or any JSON field)")
	fs.StringVar(&beforeFlag, "before", "", "only show attempts started before this RFC3339 timestamp (page backward using the STARTED column of a prior run)")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, backupsListUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	rest := fillName(fs, stderr, prog, "backups list", "a database name", fs.Args())
	if len(rest) != 1 {
		_, _ = fmt.Fprintf(stderr, "%s: backups list requires exactly one database name\n\n", prog)
		fs.Usage()
		return exitUsage
	}
	name := rest[0]

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	history, err := client.ListBackups(context.Background(), name, apiclient.ListBackupsOptions{
		Limit:  limitFlag,
		Before: beforeFlag,
	})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list backups for database %q: %w", name, err))
	}
	history = applyListOpts(history, lo)

	if err := renderResult(stdout, of.Format, of.Query, history, func() {
		printBackupHistoryTable(stdout, history)
		printBackupFailureHint(stdout, prog, history)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

// printBackupHistoryTable prints a compact, aligned table of backup
// attempts, the same shape output.go's own list-command helpers already
// establish.
func printBackupHistoryTable(out io.Writer, history []backupHistoryResource) {
	if len(history) == 0 {
		_, _ = fmt.Fprintln(out, "no backups")
		return
	}
	table := statusTable{header: []string{"ID", "LABEL", "PINNED", "TARGET", "STATUS", "SIZE", "STARTED", "FINISHED"}, col: 4}
	for _, h := range history {
		table.add(deployStatusMark(h.Status), h.ID, h.Label, pinMark(h.Pinned), h.TargetID, h.Status, backupSize(h.SizeBytes), backupAge(h.StartedAt), backupAge(h.FinishedAt))
	}
	table.write(out)
}

// printBackupFailureHint explains the newest attempt when it failed and names the retry command.
func printBackupFailureHint(out io.Writer, prog string, history []backupHistoryResource) {
	var newest backupHistoryResource
	for _, h := range history {
		if h.StartedAt > newest.StartedAt {
			newest = h
		}
	}
	if newest.Guidance == "" {
		return
	}
	_, _ = fmt.Fprintf(out, "\nLatest backup %s failed (%s): %s\nRetry: %s\n",
		newest.ID, newest.FailureKind, newest.Guidance, backupRetryCommand(prog, newest))
}

func backupRetryCommand(prog string, h backupHistoryResource) string {
	verb := "backups trigger " + h.DatabaseName
	if h.ResourceKind == "volume" {
		verb = "app-volume-backups trigger " + h.ServiceName + " " + h.VolumeName
	}
	return prog + " " + verb + " --target " + h.TargetID
}

// printWaitError prints the reason a waited operation failed, if the server recorded one.
func printWaitError(out io.Writer, msg string) {
	if msg != "" {
		_, _ = fmt.Fprintf(out, "  %s\n", msg)
	}
}

// printWaitBackupFailure adds the server's guidance and retry command to a failed waited backup.
func printWaitBackupFailure(out io.Writer, prog string, b backupHistoryResource) {
	printWaitError(out, b.Error)
	if b.Guidance != "" {
		_, _ = fmt.Fprintf(out, "  %s\n  Retry: %s\n", b.Guidance, backupRetryCommand(prog, b))
	}
}

// backupSize renders bytes in binary units; "-" means nothing was recorded.
func backupSize(n int64) string {
	if n <= 0 {
		return "-"
	}
	return humanfmt.Bytes(n)
}

// backupAge keeps an unparseable timestamp as sent rather than hiding it.
func backupAge(iso string) string {
	if iso == "" {
		return "-"
	}
	t, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		return iso
	}
	return humanAge(time.Since(t)) + " ago"
}

func backupsListUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s backups list <database> [flags]

Lists a database's backup attempt history.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print backup history as a JSON array to stdout, nothing else
  --limit int              max attempts to return (default: server default)
  --before string          only show attempts started before this RFC3339 timestamp
  --status string         only attempts whose status matches (case-insensitive)
  --sort string            sort by a field; prefix with - for descending
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
