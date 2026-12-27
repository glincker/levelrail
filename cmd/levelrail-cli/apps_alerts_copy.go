package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAppsAlertsCopy implements "apps alerts copy <app> <target>...".
func runAppsAlertsCopy(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: c411e621b306
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps alerts copy", "print the result per target as JSON to stdout and nothing else", stderr)
	dryRun := fs.Bool("dry-run", false, "list what would be copied, change nothing")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsAlertsUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest := fs.Args()
	if len(rest) < 2 {
		_, _ = fmt.Fprintf(stderr, "%s: apps alerts copy needs a source app and at least one target app\n\n%s", prog, appsAlertsUsage(prog))
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.CopyAlertRules(context.Background(), rest[0], rest[1:], *dryRun)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("copy alert rules from app %q: %w", rest[0], err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() { _, _ = fmt.Fprint(stdout, formatAlertCopy(res)) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	for _, t := range res.Results {
		if t.Status != "ok" {
			return exitCheckFailed
		}
	}
	return exitOK
}

func formatAlertCopy(res apiclient.CopyAlertRulesResult) string {
	var b strings.Builder
	verb := "added"
	if res.DryRun {
		verb = "would add"
	}
	for _, t := range res.Results {
		if t.Status != "ok" {
			fmt.Fprintf(&b, "%s: %s: %s\n", t.App, t.Status, sanitizeServerText(t.Message))
			continue
		}
		fmt.Fprintf(&b, "%s: %s %d, skipped %d\n", t.App, verb, len(t.Added), len(t.Skipped))
		for _, name := range t.Added {
			fmt.Fprintf(&b, "  + %s\n", sanitizeServerText(name))
		}
		for _, s := range t.Skipped {
			fmt.Fprintf(&b, "  - %s (%s)\n", sanitizeServerText(s.Name), sanitizeServerText(s.Reason))
		}
	}
	return b.String()
}
