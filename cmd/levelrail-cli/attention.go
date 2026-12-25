package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/brand"
)

func init() { attention.ClientCommand = brand.DefaultClientCommand() }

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
	if len(args) > 0 && args[0] == "fix" {
		return runAttentionFix(prog, args[1:], stdout, stderr, lookupEnv)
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
			return attention.Collect(context.Background(), c)
		})
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		code := renderAcrossProfiles(stdout, stderr, of, results, func(data any) {
			if items, ok := data.([]attentionItem); ok {
				printAttentionHuman(stdout, items)
			}
		})
		for _, r := range results {
			if items, ok := r.Data.([]attentionItem); ok {
				for _, it := range items {
					if it.Severity == attentionCritical {
						return exitUsage
					}
				}
			}
		}
		return code
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	items, err := attention.Collect(context.Background(), client)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if err := renderResult(stdout, of.Format, of.Query, items, func() { printAttentionHuman(stdout, items) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	for _, it := range items {
		if it.Severity == attentionCritical {
			return exitUsage
		}
	}
	return exitOK
}

func printAttentionHuman(out io.Writer, items []attentionItem) {
	if len(items) == 0 {
		_, _ = fmt.Fprintln(out, styleFor(out).paint(ansiGreen, styleFor(out).symbol("✔ ", "")+"All systems healthy."))
		return
	}
	st := styleFor(out)
	// The severity column is padded by hand so ANSI bytes never reach tabwriter's width math.
	var buf bytes.Buffer
	tw := tabwriter.NewWriter(&buf, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "KIND\tSUBJECT\tDETAIL\tNEXT\tRUN")
	for _, it := range items {
		detail := it.Detail
		if it.Fixable {
			detail += " [fixable: apps diagnose " + it.Subject + "]"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", it.Kind, it.Subject, detail, it.Action, orDash(it.Command))
	}
	_ = tw.Flush()
	lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
	for i, line := range lines {
		cell := "SEVERITY"
		if i > 0 {
			cell = items[i-1].Severity
		}
		_, _ = fmt.Fprintf(out, "%s  %s\n", severityCell(st, cell), line)
	}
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
  %[1]s attention fix <id> [--dry-run] [--yes] [--target ID]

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
--yes) or applies a safe automatic fix; for anything
else it prints the next command. IDs are in the JSON output.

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
