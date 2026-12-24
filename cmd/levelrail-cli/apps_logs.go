package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"time"

	"golang.org/x/term"

	"github.com/glincker/levelrail/internal/apiclient"
)

// stdoutIsTerminal is a variable so tests can stand in for a terminal.
var stdoutIsTerminal = func(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && term.IsTerminal(int(f.Fd())) //nolint:gosec // a terminal file descriptor always fits an int
}

// tailEntries applies --tail as a client-side trim, since the server has no line-count parameter.
func tailEntries(entries []logEntryResource, tail int) []logEntryResource {
	if tail > 0 && len(entries) > tail {
		return entries[len(entries)-tail:]
	}
	return entries
}

// runAppsLogs implements "apps logs <name>" over the historical search endpoint.
// --follow switches to the SSE live tail, which takes no query params, so the search flags are rejected with it.
func runAppsLogs(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps logs", "print entries as a JSON array to stdout and nothing else", stderr)
	var since, from, to, until, outFile, query, service string
	var helper apiclient.HelperLogQuery
	fs.StringVar(&helper.Init, "init", "", "read the log of this init step instead of the app")
	fs.StringVar(&helper.Sidecar, "sidecar", "", "read the log of this sidecar instead of the app")
	fs.IntVar(&helper.Replica, "replica", 0, "which replica a sidecar log is read from, starting at 0")
	var tail int
	var follow, noFollow, collapse, download, timestamps bool
	fs.BoolVar(&timestamps, "timestamps", false, "prefix each followed line with its time")
	fs.BoolVar(&download, "download", false, "download the log as plain text via the server export (honours --since, --from, --to, -q and --file)")
	fs.StringVar(&service, "service", "", "only this service of a multi-service app (reads <app>-<service>)")
	fs.BoolVar(&collapse, "collapse", false, "fold runs of identical consecutive lines into one entry with a count and first and last time (stored lines are untouched)")
	fs.BoolVar(&noFollow, "no-follow", false, "print stored entries and exit even on a terminal (a terminal otherwise follows live)")
	fs.StringVar(&since, "since", "", "how far back to search, e.g. \"1h\", \"30m\" (default: 1h, the server's own default window; mutually exclusive with --from and --follow)")
	fs.StringVar(&from, "from", "", "RFC3339 start of the search window (overrides --since; mutually exclusive with --follow)")
	fs.StringVar(&to, "to", "", "RFC3339 end of the search window (default: now; mutually exclusive with --follow)")
	fs.StringVar(&until, "until", "", "alias for --to")
	fs.StringVar(&outFile, "file", "", "write the entries to this new file instead of stdout (created 0600, never overwrites)")
	fs.StringVar(&query, "q", "", "search expression: words, \"exact phrase\", prefix*, OR, NOT, -word, parentheses; omitted means every log line in range (mutually exclusive with --follow)")
	fs.IntVar(&tail, "tail", 0, "only show the last N entries (with --follow, how much recent output to start from)")
	fs.IntVar(&tail, "n", 0, "shorthand for --tail")
	fs.BoolVar(&follow, "follow", false, "stream new log lines live, like \"docker logs -f\"; runs until Ctrl+C, ignores --since/--from/--to/--q/--query")
	fs.BoolVar(&follow, "f", false, "shorthand for --follow")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsLogsUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	if until != "" {
		if to != "" {
			return reportError(stdout, stderr, jsonOut, newValidationError("--to and --until are the same flag, pass one"))
		}
		to = until
	}
	appArg, ok := requireOneArg(fs, stderr, prog, "apps logs", "app name")
	if !ok {
		return exitUsage
	}
	name := serviceAppName(appArg, service)

	helperLog := helper.Init != "" || helper.Sidecar != ""
	if helperLog && (helper.Init != "" && helper.Sidecar != "" || follow || since != "" || from != "" || to != "" || collapse) {
		return reportError(stdout, stderr, jsonOut, newValidationError("pass one of --init or --sidecar, without --follow, --since, --from, --to or --collapse"))
	}

	// A terminal with no search flags wants the live tail; pipes and --json keep the stored-entries output.
	searching := download || since != "" || from != "" || to != "" || until != "" || outFile != "" || query != "" || tail != 0 || collapse || of.Query != ""
	if !follow && !noFollow && !helperLog && !searching && !jsonOut && of.Format != outputJSON && stdoutIsTerminal(stdout) {
		follow = true
	}
	if tail < 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("--tail must not be negative"))
	}
	if follow && noFollow {
		return reportError(stdout, stderr, jsonOut, newValidationError("--follow and --no-follow contradict each other"))
	}

	if follow {
		if since != "" || from != "" || to != "" || query != "" || collapse || of.Query != "" {
			return reportError(stdout, stderr, jsonOut, newValidationError("--follow is a live tail and cannot be combined with --since/--from/--to/--q/--collapse/--query"))
		}
		client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
		return runAppsLogsFollow(client, name, stdout, stderr, followOptions{format: of.Format, tail: tail, timestamps: timestamps}, lookupEnv)
	}

	fromTime, toTime, err := resolveTimeRange(timeRangeFlags{since: since, from: from, to: to}, time.Now())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	if download {
		data, derr := client.DownloadAppLogs(context.Background(), name, fromTime, toTime, query)
		if derr != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("download logs for app %q: %w", name, derr))
		}
		if werr := writeLogDownload(stdout, outFile, data); werr != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("write logs: %w", werr))
		}
		return exitOK
	}

	var entries []logEntryResource
	if helperLog {
		helper.Text, helper.Tail = query, tail
		entries, err = client.QueryHelperLogs(context.Background(), name, helper)
	} else {
		entries, err = client.QueryLogsCollapsed(context.Background(), name, fromTime, toTime, query, collapse)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("query logs for app %q: %w", name, err))
	}
	entries = tailEntries(entries, tail)
	if len(entries) == 0 && !jsonOut && !helperLog {
		hintBuildingDeploy(client, prog, name, stderr)
	}

	out := stdout
	if outFile != "" {
		f, ferr := os.OpenFile(outFile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // path is the operator's own flag
		if ferr != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("open --file: %w", ferr))
		}
		defer func() { _ = f.Close() }()
		out = f
	}
	if err := renderResult(out, of.Format, of.Query, entries, func() { printLogEntriesHuman(out, entries) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

type followOptions struct {
	format     outputFormat
	tail       int
	timestamps bool
}

// runAppsLogsFollow streams lines until Ctrl+C, reconnecting after a drop. JSON output is JSON Lines.
func runAppsLogsFollow(client *Client, name string, stdout, stderr io.Writer, opts followOptions, lookupEnv func(string) (string, bool)) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Only the first connection is trimmed; a reconnect needs the full backfill to cover the gap.
	tail := opts.tail
	err := followLogStream(ctx, stderr, logFollowWindow(lookupEnv), func(ctx context.Context, on func(logStreamEntry) error) error {
		n := tail
		tail = 0
		return client.StreamLogsTail(ctx, name, n, on)
	}, func(e logStreamEntry) error {
		if opts.timestamps && opts.format != outputJSON {
			if at, perr := time.Parse(time.RFC3339Nano, e.At); perr == nil {
				if _, werr := fmt.Fprintf(stdout, "%s ", at.Format(time.RFC3339)); werr != nil {
					return werr
				}
			}
		}
		return printStreamEntry(stdout, opts.format, e)
	})
	if err != nil && !errors.Is(err, context.Canceled) {
		return reportError(stdout, stderr, opts.format == outputJSON, fmt.Errorf("stream logs for app %q: %w", name, err))
	}
	return exitOK
}

func printStreamEntry(w io.Writer, format outputFormat, e logStreamEntry) error {
	if format == outputJSON {
		return writeJSONLine(w, e)
	}
	_, err := fmt.Fprintf(w, "%s %s\n", e.Stream, e.Line)
	return err
}

const (
	// envLogFollowRetryWindow is how long follow keeps reconnecting; 0 turns reconnecting off.
	envLogFollowRetryWindow     = "APP_LOG_FOLLOW_RETRY_WINDOW"
	defaultLogFollowRetryWindow = 2 * time.Minute
	logFollowHistory            = 1000
)

var (
	logFollowBackoffBase = 500 * time.Millisecond
	logFollowBackoffMax  = 10 * time.Second
)

func logFollowWindow(lookupEnv func(string) (string, bool)) time.Duration {
	if v, ok := lookupEnv(envLogFollowRetryWindow); ok {
		if d, err := time.ParseDuration(v); err == nil && d >= 0 {
			return d
		}
	}
	return defaultLogFollowRetryWindow
}

// replayFilter drops the lines a reconnect replays, since the server has no resume cursor.
type replayFilter struct {
	history   []logStreamEntry
	cands     []int
	lastAt    time.Time
	replaying bool
	first     bool
}

func (f *replayFilter) restart() {
	f.replaying, f.first, f.cands = len(f.history) > 0, true, nil
}

func (f *replayFilter) replayed(e logStreamEntry) bool {
	if !f.replaying || e.Stream == "system" {
		return false
	}
	if at, err := time.Parse(time.RFC3339Nano, e.At); err == nil && !f.lastAt.IsZero() {
		f.replaying = at.Before(f.lastAt) || (at.Equal(f.lastAt) && slices.Contains(f.history, e))
		return f.replaying
	}
	var next []int
	if f.first {
		for i, h := range f.history {
			if h == e {
				next = append(next, i)
			}
		}
		f.first = false
	} else {
		for _, c := range f.cands {
			if c+1 < len(f.history) && f.history[c+1] == e {
				next = append(next, c+1)
			}
		}
	}
	f.cands = next
	f.replaying = len(next) > 0
	return f.replaying
}

func (f *replayFilter) add(e logStreamEntry) {
	if e.Stream == "system" {
		return
	}
	if at, err := time.Parse(time.RFC3339Nano, e.At); err == nil && at.After(f.lastAt) {
		f.lastAt = at
	}
	f.history = append(f.history, e)
	if len(f.history) > logFollowHistory {
		f.history = f.history[len(f.history)-logFollowHistory:]
	}
}

func retryableStreamError(err error) bool {
	var apiErr *apiclient.APIError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode >= 500 || apiErr.StatusCode == http.StatusTooManyRequests
	}
	return true
}

// followLogStream reopens a live tail that ends for any reason but Ctrl+C. A first
// connection that never opens fails at once; later drops retry within window.
func followLogStream(ctx context.Context, stderr io.Writer, window time.Duration,
	stream func(context.Context, func(logStreamEntry) error) error, emit func(logStreamEntry) error) error {
	var filter replayFilter
	var lostAt time.Time
	delay := logFollowBackoffBase
	connected := false
	for {
		started := time.Now()
		fresh := false
		var emitErr error
		filter.restart()
		err := stream(ctx, func(e logStreamEntry) error {
			if filter.replayed(e) {
				return nil
			}
			fresh = true
			filter.add(e)
			emitErr = emit(e)
			return emitErr
		})
		switch {
		case emitErr != nil:
			return emitErr
		case ctx.Err() != nil:
			return nil
		case window <= 0 || (err != nil && !retryableStreamError(err)):
			return err
		}
		connected = connected || err == nil || fresh || errors.Is(err, io.ErrUnexpectedEOF)
		if !connected {
			return err
		}
		if fresh || time.Since(started) > logFollowBackoffMax {
			lostAt, delay = time.Time{}, logFollowBackoffBase
		}
		if lostAt.IsZero() {
			lostAt = time.Now()
		}
		if time.Since(lostAt) >= window {
			if err == nil {
				err = errors.New("server closed the stream")
			}
			return fmt.Errorf("log stream lost, gave up after %s: %w", window, err)
		}
		_, _ = fmt.Fprintf(stderr, "log stream dropped, reconnecting in %s\n", delay)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(delay):
		}
		delay = min(delay*2, logFollowBackoffMax)
	}
}

func appsLogsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps logs <name> [flags]
  %[1]s apps logs <name> --follow [flags]

Searches an app's already-stored log entries (historical search). Add
--follow (or -f) to stream new lines live instead, the same SSE
connection the dashboard's live log viewer uses; it runs until Ctrl+C and
does not accept --since/--from/--to/--q/--query. --tail sets how much recent
output it starts from and --timestamps prints each line's time. A dropped stream is
reopened for up to APP_LOG_FOLLOW_RETRY_WINDOW (default 2m, 0 turns it off).

On a terminal with no search flags the command follows live by default;
pass --no-follow for stored entries. Piped output and --json never follow.
Use --service S for one service of a multi-service app.

Output goes to stdout only (errors and usage go to stderr), so redirect
it to save a copy: %[1]s apps logs <name> --since 24h > app.log

Flags:
  --since string          how far back to search, e.g. "1h", "30m" (default: 1h)
  --from string            RFC3339 start of the search window (overrides --since)
  --to string                RFC3339 end of the search window (default: now)
  --until string           alias for --to
  --download                 download the log as plain text via the server export (honours the time range, -q and --file)
  --file string              write the entries to a new file instead of stdout
  --q string                  full-text search phrase (default: every line in range)
  --tail, -n int         only show the last N entries (with --follow, start from the last N)
  --timestamps           with --follow, print the time of each line
  --service string       only this service of a multi-service app
  --init string          log of one init step (names: apps get)
  --sidecar string       log of one sidecar (names: apps get)
  --replica int          replica a sidecar log is read from (default 0)
  --collapse               fold runs of identical lines into one entry with a count and time span
  --no-follow            stored entries even on a terminal
  --follow, -f              stream new log lines live until Ctrl+C, instead of a historical search
  --token string           API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                     print entries as a JSON array to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

// hintBuildingDeploy points at the build log when an app has no runtime logs because its first deploy is still building.
func hintBuildingDeploy(client *Client, prog, name string, stderr io.Writer) {
	attempts, err := client.ListDeployAttempts(context.Background(), name)
	if err != nil {
		return
	}
	for _, a := range attempts {
		if a.Status == "building" || a.Status == "queued" {
			_, _ = fmt.Fprintf(stderr, "no container logs yet, deploy %s is %s: %s\n", a.ID, a.Status, followHint(prog, name, a.ID))
			return
		}
	}
}
