package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"
)

func runAuditLog(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "audit-log", "print audit log entries as a JSON array to stdout and nothing else", stderr)
	var limitFlag int
	var failedFlag bool
	var sinceFlag, untilFlag, actorFlag, statusFlag, exportFlag string
	var searchFlag, beforeFlag, pathFlag, methodFlag, clientKindFlag, formatFlag, outputFileFlag, agentFlag, resourceFlag, actionsFlag string
	fs.StringVar(&resourceFlag, "resource", "", `only show entries for one resource: "domain:<name>", "zone:<name>" or "app:<name>"`)
	fs.StringVar(&actionsFlag, "actions", "", `comma separated action prefixes, e.g. "dns_record.,proxy_route.,domain."`)
	fs.IntVar(&limitFlag, "limit", 0, "max entries to return (default: server default)")
	fs.StringVar(&beforeFlag, "before", "", "only show entries created before this RFC3339 timestamp (page backward using the TIME column of a prior run)")
	fs.StringVar(&pathFlag, "path", "", "only show entries for this exact request path")
	pathUnderFlag := fs.String("path-under", "", "only show entries for this request path and everything below it")
	fs.StringVar(&methodFlag, "method", "", "only show entries for this exact HTTP method")
	fs.StringVar(&clientKindFlag, "client-kind", "", `only show entries from this caller surface: "cli", "dashboard", "mcp", or "api"`)
	fs.StringVar(&searchFlag, "search", "", "case-insensitive substring match across actor, ability, method, path and remote address")
	fs.StringVar(&agentFlag, "agent", "", "only show entries made with a token labeled with this agent name")
	fs.BoolVar(&failedFlag, "failed", false, "only show failed requests (status code 400 or higher)")
	fs.StringVar(&formatFlag, "format", "", `output format: "csv" exports entries as CSV instead of the default table/--json/--output output`)
	fs.StringVar(&outputFileFlag, "output-file", "", "write the csv export to this file instead of stdout (only meaningful with --format csv; not to be confused with --output, which picks json/table/text rendering)")
	fs.StringVar(&sinceFlag, "since", "", `only entries newer than this: a duration like "24h" or "7d", or an RFC3339 timestamp`)
	fs.StringVar(&untilFlag, "until", "", "only entries older than this: a duration ago or an RFC3339 timestamp")
	fs.StringVar(&actorFlag, "actor", "", "only entries by this exact actor name")
	fs.StringVar(&statusFlag, "status", "", `"failed" keeps only failed requests (same as --failed)`)
	fs.StringVar(&exportFlag, "export", "", `shorthand for --format: "csv" exports the filtered entries`)
	csvFlag := fs.Bool("csv", false, "shorthand for --format csv")
	var followFlag bool
	var intervalFlag time.Duration
	fs.BoolVar(&followFlag, "follow", false, "keep printing new entries until interrupted")
	fs.DurationVar(&intervalFlag, "interval", 5*time.Second, "poll interval with --follow")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, auditLogUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	if exportFlag != "" {
		formatFlag = exportFlag
	}
	if *csvFlag {
		formatFlag = "csv"
	}
	if statusFlag != "" && statusFlag != "failed" {
		_, _ = fmt.Fprintf(stderr, "%s: unsupported --status %q, only \"failed\" is supported\n\n", prog, statusFlag)
		fs.Usage()
		return exitUsage
	}
	failedFlag = failedFlag || statusFlag == "failed"
	now := time.Now()
	sinceTS, err := resolveAuditTime(sinceFlag, now)
	if err == nil {
		var untilTS string
		if untilTS, err = resolveAuditTime(untilFlag, now); err == nil {
			untilFlag = untilTS
		}
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %v\n\n", prog, err)
		fs.Usage()
		return exitUsage
	}
	if formatFlag != "" && formatFlag != "csv" {
		_, _ = fmt.Fprintf(stderr, "%s: unsupported --format %q, only \"csv\" is supported\n\n", prog, formatFlag)
		fs.Usage()
		return exitUsage
	}
	if outputFileFlag != "" && formatFlag != "csv" {
		_, _ = fmt.Fprintf(stderr, "%s: --output-file requires --format csv\n\n", prog)
		fs.Usage()
		return exitUsage
	}

	if followFlag && (formatFlag == "csv" || beforeFlag != "" || untilFlag != "" || intervalFlag <= 0) {
		_, _ = fmt.Fprintf(stderr, "%s: --follow cannot be combined with --format csv, --before or --until, and needs a positive --interval\n\n", prog)
		fs.Usage()
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	opts := listAuditLogOptions{Limit: limitFlag, Before: beforeFlag, Path: pathFlag, PathUnder: *pathUnderFlag, Method: methodFlag, ClientKind: clientKindFlag, Search: searchFlag, FailedOnly: failedFlag, Agent: agentFlag, Resource: resourceFlag, Actions: actionsFlag, Since: sinceTS, Until: untilFlag, Actor: actorFlag}

	if formatFlag == "csv" {
		return runAuditLogExportCSV(context.Background(), client, opts, outputFileFlag, stdout, stderr, of)
	}

	if followFlag {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := followAuditLog(ctx, client, opts, intervalFlag, of, stdout); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("follow audit log: %w", err))
		}
		return exitOK
	}

	entries, err := client.ListAuditLog(context.Background(), opts)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list audit log: %w", err))
	}

	return renderOrFail(stdout, stderr, of, entries, func() { printAuditLogTable(stdout, entries) })
}

// runAuditLogExportCSV downloads the CSV export and writes it to
// outputPath, or to stdout when outputPath is empty.
func runAuditLogExportCSV(ctx context.Context, client *Client, opts listAuditLogOptions, outputPath string, stdout, stderr io.Writer, of outputFlags) int {
	jsonOut := of.Format == outputJSON
	data, err := downloadAllAuditCSV(ctx, client, opts, stderr)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("export audit log csv: %w", err))
	}

	if outputPath == "" {
		if _, err := stdout.Write(data); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitNetwork
		}
		return exitOK
	}

	if err := os.WriteFile(outputPath, data, 0o600); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("write %s: %w", outputPath, err))
	}
	return renderOrFail(stdout, stderr, of, map[string]string{"file": outputPath}, func() {
		_, _ = fmt.Fprintf(stdout, "wrote %s\n", outputPath)
	})
}

// printAuditLogTable prints a compact, aligned table of audit log
// entries, the same shape output.go's own list-command helpers already
// establish.
func printAuditLogTable(out io.Writer, entries []auditLogEntryResource) {
	if len(entries) == 0 {
		_, _ = fmt.Fprintln(out, "no audit log entries")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tTIME\tACTOR\tAGENT\tCLIENT\tABILITY\tMETHOD\tPATH\tSTATUS")
	for _, e := range entries {
		agent := orDash(e.AgentName)
		if e.AgentClient != "" {
			agent += " via " + e.AgentClient
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s (%s)\t%s\t%s\t%s\t%s\t%s\t%d\n", e.ID, e.CreatedAt, e.ActorName, e.ActorType, agent, e.ClientKind, e.Ability, e.Method, e.Path, e.StatusCode)
	}
	_ = tw.Flush()
}

func auditLogUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s audit-log [flags]

Lists every recorded write/deploy/root-tier request, plus automatic
certificate renewals, newest first (read-only requests aren't recorded).
Requires an admin/root-scoped token, the same as the underlying API route.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print entries as a JSON array to stdout, nothing else
  --limit int              max entries to return (default: server default)
  --follow                 keep printing new entries, oldest first, until Ctrl-C (--json: one object per line)
  --interval duration      poll interval with --follow (default 5s)
  --before string          only show entries created before this RFC3339 timestamp
  --path string             only show entries for this exact request path
  --path-under string       only show entries for this request path and everything below it
  --method string          only show entries for this exact HTTP method
  --client-kind string    only show entries from this caller surface: "cli", "dashboard", "mcp", or "api"
  --search string          case-insensitive substring match across actor, ability, method, path and remote address
  --agent string           only show entries made with a token labeled with this agent name
  --resource string        only show entries for "domain:<name>", "zone:<name>" or "app:<name>"
  --actions string         comma separated action prefixes, e.g. "dns_record.,proxy_route.,domain."
  --since string           only entries newer than a duration ("24h", "7d") or an RFC3339 timestamp
  --until string           only entries older than a duration ago or an RFC3339 timestamp
  --actor string           only entries by this exact actor name
  --status string          "failed" keeps only failed requests
  --csv                     same as --format csv
  --export string          "csv" exports the filtered entries (same as --format csv)
  --failed                  only show failed requests (status code 400 or higher)
  --format string          "csv" exports entries as CSV instead of the default table/--json/--output output
  --output-file string     write the csv export to this file instead of stdout (requires --format csv)
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table)
  --query string           JMESPath expression to filter the result before printing
  -h, --help              show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

// resolveAuditTime turns "24h", "7d" or an RFC3339 value into an RFC3339 timestamp.
func resolveAuditTime(raw string, now time.Time) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if _, err := time.Parse(time.RFC3339, raw); err == nil {
		return raw, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil && strings.HasSuffix(raw, "d") {
		var days int
		if days, err = strconv.Atoi(strings.TrimSuffix(raw, "d")); err == nil {
			d = time.Duration(days) * 24 * time.Hour
		}
	}
	if err != nil || d < 0 {
		return "", fmt.Errorf("invalid time %q: use a duration like 24h or 7d, or an RFC3339 timestamp", raw)
	}
	return now.Add(-d).UTC().Format(time.RFC3339), nil
}

// auditCSVPageSize mirrors the API's largest page; the export pages with
// --before until the server says nothing is left, so no row is silently cut off.
const auditCSVPageSize = 200

const (
	auditCSVIDColumn   = 0
	auditCSVTimeColumn = 9
)

// downloadAllAuditCSV fetches CSV pages and joins them under one header. An
// explicit --limit stays a single request and warns when rows were cut.
func downloadAllAuditCSV(ctx context.Context, client *Client, opts listAuditLogOptions, stderr io.Writer) ([]byte, error) {
	if opts.Limit > 0 {
		data, cut, err := client.DownloadAuditLogCSVPage(ctx, opts)
		if cut {
			_, _ = fmt.Fprintln(stderr, "warning: output truncated: more rows match than --limit allows (the server caps a page at 200); omit --limit to export everything")
		}
		return data, err
	}
	opts.Limit = auditCSVPageSize
	var all [][]string
	seen := map[string]bool{}
	for {
		page, more, err := client.DownloadAuditLogCSVPage(ctx, opts)
		if err != nil {
			return nil, err
		}
		recs, err := csv.NewReader(bytes.NewReader(page)).ReadAll()
		if err != nil {
			return nil, fmt.Errorf("parse csv page: %w", err)
		}
		if len(recs) == 0 {
			break
		}
		if len(all) == 0 {
			all = append(all, recs[0])
		}
		added := 0
		for _, row := range recs[1:] {
			if len(row) > auditCSVTimeColumn && !seen[row[auditCSVIDColumn]] {
				seen[row[auditCSVIDColumn]] = true
				all = append(all, row)
				added++
			}
		}
		// Servers before X-Audit-Truncated never send it, so a full page also means "maybe more".
		more = more || len(recs)-1 == auditCSVPageSize
		if !more || len(recs) < 2 {
			break
		}
		last := recs[len(recs)-1]
		at, perr := time.Parse(time.RFC3339Nano, last[auditCSVTimeColumn])
		if perr != nil || added == 0 {
			return nil, errors.New("export incomplete: could not advance past a page of rows sharing one timestamp")
		}
		// One nanosecond past the last row re-reads rows tied with it; seen drops the repeats.
		opts.Before = at.Add(time.Nanosecond).UTC().Format(time.RFC3339Nano)
	}
	var buf bytes.Buffer
	if err := csv.NewWriter(&buf).WriteAll(all); err != nil {
		return nil, fmt.Errorf("write csv: %w", err)
	}
	return buf.Bytes(), nil
}
