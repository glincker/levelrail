package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func runDatabasesLogs(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "databases logs", "print entries as a JSON array to stdout and nothing else", stderr)
	var since, from, to, query, outFile string
	var tail int
	var follow, noFollow bool
	fs.StringVar(&since, "since", "", "how far back to search, e.g. \"1h\", \"30m\" (default: 1h, the server's own default window; mutually exclusive with --from and --follow)")
	fs.StringVar(&from, "from", "", "RFC3339 start of the search window (overrides --since; mutually exclusive with --follow)")
	fs.StringVar(&to, "to", "", "RFC3339 end of the search window (default: now; mutually exclusive with --follow)")
	fs.StringVar(&query, "q", "", "full-text search phrase; omitted means every log line in range (mutually exclusive with --follow)")
	fs.IntVar(&tail, "tail", 0, "only show the last N entries (applied client-side; mutually exclusive with --follow)")
	fs.StringVar(&outFile, "file", "", "download the window as plain text into this new file (created 0600, never overwrites; mutually exclusive with --follow, --tail and --query)")
	fs.BoolVar(&follow, "follow", false, "stream new log lines live, like \"docker logs -f\"; runs until Ctrl+C, ignores --since/--from/--to/--q/--tail/--query")
	fs.BoolVar(&follow, "f", false, "shorthand for --follow")
	fs.BoolVar(&noFollow, "no-follow", false, "print stored entries even on a terminal")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, databasesLogsUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	rest := fillName(fs, stderr, prog, "databases logs", "a database name", fs.Args())
	if len(rest) != 1 {
		_, _ = fmt.Fprintf(stderr, "%s: databases logs requires exactly one database name\n\n", prog)
		fs.Usage()
		return exitUsage
	}
	name := rest[0]

	// A terminal with no search flags wants the live tail; pipes and --json keep the stored entries.
	searching := since != "" || from != "" || to != "" || query != "" || tail != 0 || outFile != "" || of.Query != ""
	if !follow && !noFollow && !searching && !jsonOut && of.Format != outputJSON && stdoutIsTerminal(stdout) {
		follow = true
	}
	if follow && noFollow {
		return reportError(stdout, stderr, jsonOut, newValidationError("--follow and --no-follow contradict each other"))
	}

	if follow {
		if since != "" || from != "" || to != "" || query != "" || tail != 0 || of.Query != "" || outFile != "" {
			return reportError(stdout, stderr, jsonOut, newValidationError("--follow is a live tail and cannot be combined with --since/--from/--to/--q/--tail/--query"))
		}
		client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
		return runDatabasesLogsFollow(client, name, stdout, stderr, of.Format, lookupEnv)
	}

	if tail < 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("--tail must not be negative"))
	}

	fromTime, toTime, err := resolveTimeRange(timeRangeFlags{since: since, from: from, to: to}, time.Now())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	if outFile != "" {
		if tail != 0 || of.Query != "" {
			return reportError(stdout, stderr, jsonOut, newValidationError("--file downloads plain text and cannot be combined with --tail or --query"))
		}
		return downloadDatabaseLogsToFile(client, name, outFile, fromTime, toTime, query, stdout, stderr, jsonOut)
	}

	entries, err := client.QueryDatabaseLogs(context.Background(), name, fromTime, toTime, query)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("query logs for database %q: %w", name, err))
	}
	entries = tailEntries(entries, tail)

	return writeResult(stdout, stderr, of, entries, func() { printLogEntriesHuman(stdout, entries) })
}

// downloadDatabaseLogsToFile fetches the server's text export before creating the file, so a failed call leaves nothing behind.
func downloadDatabaseLogsToFile(client *Client, name, path string, from, to time.Time, query string, stdout, stderr io.Writer, jsonOut bool) int {
	data, err := client.DownloadDatabaseLogs(context.Background(), name, from, to, query)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("download logs for database %q: %w", name, err))
	}
	f, err := openSecretFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("open --file: %w", err))
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("write --file: %w", err))
	}
	if err := f.Close(); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("close --file: %w", err))
	}
	_, _ = fmt.Fprintf(stderr, "wrote %d bytes to %s\n", len(data), path)
	return exitOK
}

// runDatabasesLogsFollow mirrors runAppsLogsFollow (apps_logs.go), the
// database-log-stream equivalent.
func runDatabasesLogsFollow(client *Client, name string, stdout, stderr io.Writer, format outputFormat, lookupEnv func(string) (string, bool)) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	err := followLogStream(ctx, stderr, logFollowWindow(lookupEnv), func(ctx context.Context, on func(logStreamEntry) error) error {
		return client.StreamDatabaseLogs(ctx, name, on)
	}, func(e logStreamEntry) error { return printStreamEntry(stdout, format, e) })
	if err != nil && !errors.Is(err, context.Canceled) {
		return reportError(stdout, stderr, format == outputJSON, fmt.Errorf("stream logs for database %q: %w", name, err))
	}
	return exitOK
}

func databasesLogsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s databases logs <name> [flags]
  %[1]s databases logs <name> --follow [flags]

Searches a managed database's already-stored log entries (historical
search). On a terminal with no search flags it streams new lines live, the same
as --follow (or -f); --no-follow keeps the historical search. This is the same
SSE connection the dashboard's live log viewer uses; it runs until
Ctrl+C and does not accept --since/--from/--to/--q/--tail/--query. A dropped
stream is reopened for up to APP_LOG_FOLLOW_RETRY_WINDOW (default 2m, 0 is off).

Output goes to stdout only (errors and usage go to stderr), so redirect
it to save a copy: %[1]s databases logs <name> --since 24h > db.log

Flags:
  --since string          how far back to search, e.g. "1h", "30m" (default: 1h)
  --from string            RFC3339 start of the search window (overrides --since)
  --to string                RFC3339 end of the search window (default: now)
  --q string                  full-text search phrase (default: every line in range)
  --tail int                  only show the last N entries (client-side)
  --file string               download the window as plain text into a new file (0600, never overwrites)
  --follow, -f              stream new log lines live until Ctrl+C, instead of a historical search
  --no-follow                print stored entries even on a terminal
  --token string           API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                     print entries as a JSON array to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
