package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runSecretsAges(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: bbb432fcb133
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "secrets ages", "print the ages as JSON", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s secrets ages <app> [flags]\n\nShows when each secret of an app was last set or rotated. Names and times only, never values.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "secrets ages", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	keys, err := client.ListSecrets(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list secret ages for app %q: %w", name, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, keys, func() { printSecretKeysHuman(stdout, keys) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func runSecretsStale(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "secrets stale", "print the report as JSON", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s secrets stale [flags]\n\nLists secrets older than the rotation warning age. Names and times only, never values.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.StaleSecrets(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("stale secrets: %w", err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() { printStaleSecretsHuman(stdout, res) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printStaleSecretsHuman(out io.Writer, res apiclient.StaleSecretsResponse) {
	if res.Total == 0 {
		_, _ = fmt.Fprintf(out, "no secrets older than %d days\n", res.MaxAgeDays)
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "SCOPE\tOWNER\tKEY\tAGE")
	for _, s := range res.Items {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", s.Scope, s.Owner, s.Key, formatSecretAge(s.UpdatedAt))
	}
	_ = tw.Flush()
	if res.Total > len(res.Items) {
		_, _ = fmt.Fprintf(out, "showing %d of %d secrets older than %d days\n", len(res.Items), res.Total, res.MaxAgeDays)
	}
}
