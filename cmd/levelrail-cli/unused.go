package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runUnused implements "unused": GET /api/v1/unused-report. It only lists.
func runUnused(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: ae48669eb10e
	c := newProtectionCmd(prog, "unused", unusedUsage(prog), stdout, stderr, lookupEnv)
	if _, exit, ok := c.parse(args, 0); !ok {
		return exit
	}
	rep, err := c.client.UnusedReport(context.Background())
	if err != nil {
		return c.fail(fmt.Errorf("unused report: %w", err))
	}
	return c.render(rep, func() { printUnused(stdout, prog, rep) })
}

func printUnused(out io.Writer, prog string, rep apiclient.UnusedReport) {
	if rep.Total == 0 && len(rep.Databases) == 0 {
		_, _ = fmt.Fprintln(out, "nothing unused found")
		printKeptDatabases(out, rep)
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "KIND\tNAME\tDETAIL")
	for _, a := range rep.Apps {
		_, _ = fmt.Fprintf(tw, "app\t%s\tstopped %d days\n", a.Name, a.IdleDays)
	}
	for _, s := range rep.Secrets {
		name := s.Name
		if s.Owner != "" {
			name = s.Owner + "/" + s.Name
		}
		_, _ = fmt.Fprintf(tw, "secret\t%s\t%s\n", name, s.Reason)
	}
	for _, r := range rep.Routes {
		_, _ = fmt.Fprintf(tw, "route\t%s\t%s\n", r.Domain, r.Reason)
	}
	for _, d := range rep.Databases {
		_, _ = fmt.Fprintf(tw, "database\t%s\t%s\n", d.Name, d.Why)
	}
	_ = tw.Flush()
	printKeptDatabases(out, rep)
	_, _ = fmt.Fprintln(out, "\n"+rep.Note)
	for _, d := range rep.Databases {
		_, _ = fmt.Fprintf(out, "back up and stop it: %s databases retire %s\n", prog, d.Name)
	}
}

// printKeptDatabases says why the other databases are not listed as unused.
func printKeptDatabases(out io.Writer, rep apiclient.UnusedReport) {
	if rep.DatabasesNote != "" {
		_, _ = fmt.Fprintln(out, "\n"+rep.DatabasesNote)
	}
	if len(rep.DatabasesKept) == 0 {
		return
	}
	_, _ = fmt.Fprintln(out, "\ndatabases that are or may be in use:")
	for _, k := range rep.DatabasesKept {
		_, _ = fmt.Fprintf(out, "  %s: %s\n", k.Name, describeDatabaseUses(k))
	}
}

func describeDatabaseUses(k apiclient.UnusedKeptDatabase) string {
	details := make([]string, len(k.Uses))
	for i, u := range k.Uses {
		details[i] = u.Detail
	}
	return strings.Join(details, "; ")
}

func unusedUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s unused [flags]

Lists stopped apps, unreferenced secrets (names only), domains pointing at
stopped or deleted apps, and running databases with no known use. For every
other database it says why it is kept. It never deletes anything.

Flags:
  --token string    API token (default: %[2]s env var, then the credentials file)
  --api-url string  control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string  named credentials profile to read
  --json            print the result as JSON to stdout, nothing else
  --output string   output format: json, ndjson, yaml, table, wide, text or name
  --query string    JMESPath expression to filter the result before printing
  -h, --help        show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
