package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/brand"
)

func init() { attention.ClientCommand = brand.DefaultClientCommand() }

// useCommandName makes hints repeat the binary name the user typed.
func useCommandName(prog string) { attention.ClientCommand = prog }

const attentionSeverityWidth = len("SEVERITY")

const (
	attentionCritical = attention.Critical
	attentionWarning  = attention.Warning
)

type (
	attentionItem  = attention.Item
	attentionInput = attention.Input
)

func buildAttentionItems(in attentionInput) []attentionItem { return attention.Build(in) }

// runAttention implements "attention": the CLI side of the dashboard's
// Status page. Exit code is 1 when any item is critical.
func runAttention(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 {
		switch args[0] {
		case "fix":
			return runAttentionFix(prog, args[1:], stdout, stderr, lookupEnv)
		case "history":
			return runAttentionHistory(prog, args[1:], stdout, stderr, lookupEnv)
		case "notify":
			return runAttentionNotify(prog, args[1:], stdout, stderr, lookupEnv)
		}
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "attention", "print attention items as a JSON array to stdout and nothing else", stderr)
	allProfilesP := registerAllProfiles(fs)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, attentionUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if *allProfilesP {
		results, err := runAcrossProfiles(prog, lookupEnv, func(c *Client) (any, error) {
			items, unread, err := attention.CollectReport(context.Background(), c)
			return attentionReport{items, unread}, err
		})
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		code := renderAcrossProfiles(stdout, stderr, of, results, func(data any) {
			if rep, ok := data.(attentionReport); ok {
				rep.print(stdout)
			}
		})
		critical := false
		for _, r := range results {
			rep, ok := r.Data.(attentionReport)
			if !ok || r.Err != nil {
				continue
			}
			failed := noteUnread(stderr, "profile "+r.Profile+": ", rep.unread)
			if code == exitOK && failed != nil {
				code = exitCodeForError(failed)
			}
			critical = critical || hasCritical(rep.items)
		}
		if critical {
			return exitUsage
		}
		return code
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	items, unread, err := attention.CollectReport(context.Background(), client)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if err := renderResult(stdout, of.Format, of.Query, items, func() { attentionReport{items, unread}.print(stdout) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	failed := noteUnread(stderr, "", unread)
	switch {
	case hasCritical(items):
		return exitUsage
	case failed != nil:
		return exitCodeForError(failed)
	}
	return exitOK
}

func hasCritical(items []attentionItem) bool {
	return slices.ContainsFunc(items, func(it attentionItem) bool { return it.Severity == attentionCritical })
}

// attentionReport is a list plus the sources behind it that could not be read.
type attentionReport struct {
	items  []attentionItem
	unread []error
}

// MarshalJSON keeps the JSON output the plain item array.
func (r attentionReport) MarshalJSON() ([]byte, error) { return json.Marshal(r.items) }

// print never claims the system is healthy on a partial read.
func (r attentionReport) print(out io.Writer) {
	if len(r.items) == 0 && len(r.unread) > 0 {
		_, _ = fmt.Fprintln(out, "Nothing found in what could be read.")
		return
	}
	printAttentionHuman(out, r.items)
}

// noteUnread lists unread sources and returns the first failure that is not expected.
// 403 and 404 are expected: a narrow token or an older server.
func noteUnread(w io.Writer, prefix string, unread []error) (failed error) {
	for _, err := range unread {
		var apiErr *apiclient.APIError
		note := ""
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusForbidden {
			note = " (skipped: this sign-in is not allowed to read it)"
		}
		_, _ = fmt.Fprintf(w, "%sCould not check: %v%s\n", prefix, err, note)
		if errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusForbidden || apiErr.StatusCode == http.StatusNotFound) {
			continue
		}
		if failed == nil {
			failed = err
		}
	}
	return failed
}

func printAttentionHuman(out io.Writer, items []attentionItem) {
	if len(items) == 0 {
		_, _ = fmt.Fprintln(out, styleFor(out).paint(ansiGreen, styleFor(out).symbol("✔ ", "")+"All systems healthy."))
		return
	}
	st := styleFor(out)
	// The severity column is padded by hand so ANSI bytes never reach tabwriter's width math.
	var buf bytes.Buffer
	tw := tabwriter.NewWriter(termWriter(&buf), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "KIND\tSUBJECT\tDETAIL\tNEXT\tRUN")
	for _, it := range items {
		// One row per item: a newline or tab in a detail would break the severity column.
		detail := flattenCell(it.Detail)
		if it.Fixable {
			detail += " [fixable: apps diagnose " + it.Subject + "]"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", it.Kind, flattenCell(it.Subject), detail, flattenCell(it.Action), orDash(flattenCell(it.Command)))
	}
	_ = tw.Flush()
	lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
	for i, line := range lines {
		cell := "SEVERITY"
		if n := i - 1; n >= 0 && n < len(items) {
			cell = items[n].Severity
		}
		_, _ = fmt.Fprintf(out, "%s  %s\n", severityCell(st, cell), line)
	}
	if n := countFixAll(items); n > 0 {
		_, _ = fmt.Fprintf(out, "\n%d may be fixable: %s attention fix --all\n", n, cliProg)
	}
}

func flattenCell(s string) string { return strings.Join(strings.Fields(s), " ") }

const errorCellWidth = 120

// errorCell is a run error on one line, cut to errorCellWidth.
func errorCell(s string) string { return cutRunes(flattenCell(s), errorCellWidth, "...") }

// cutRunes returns s, or its first n-1 runes and mark when it has more than n.
func cutRunes(s string, n int, mark string) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + mark
}

// severityCell pads to a fixed visible width, then colors, so alignment ignores escape bytes.
func severityCell(st termStyle, sev string) string {
	padded := fmt.Sprintf("%-*s", attentionSeverityWidth, sev)
	switch sev {
	case attentionCritical:
		return st.paint(ansiRed, padded)
	case attentionWarning:
		return st.paint(ansiYellow, padded)
	}
	return padded
}

func attentionUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s attention [flags]
  %[1]s attention fix <id> [--dry-run] [--yes] [--target ID] [--token-file F]
  %[1]s attention fix --all [--yes --plan HASH] [--target ID]
  %[1]s attention history [--open] [--limit N]
  %[1]s attention notify show|set

Lists everything that needs attention right now: failing apps, failed
deploys from the last 24 hours, low disk space (warn under 10 percent free,
critical under 5), offline nodes, nodes that must be re-enrolled, agent certificates
whose renewal is failing (with the agent's last error), expired or expiring certificates,
doctor warnings or failures, CLI logins waiting, expired or denied, API
tokens about to expire, failed data copies, overdue backups and pending
invitations. A token only sees what its abilities allow.
Exit code is 1 if any item is critical, 0 otherwise.

Each item carries a runnable command. "attention fix <id>" retries a failed
deploy, starts an overdue backup, runs a failing scheduled task once (with
--yes), resumes a paused monitor or backup schedule, enables a disabled task,
runs a failed sleep action, rolls back after new errors (all with --yes) or
applies a safe automatic fix; for anything
else it prints the next command. IDs are in the JSON output. "attention fix
--all" prints one plan and its hash. With --yes --plan HASH it runs exactly that
plan; with --yes alone it asks first. Restore drills, base image rebuilds,
ending maintenance, replacing a log drain credential and cleanups that delete data are left for their own id. A source that cannot be read is
reported and the exit code is not 0.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --all-profiles       run against every saved profile, each row tagged with its profile
  --json                    print attention items as a JSON array to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
