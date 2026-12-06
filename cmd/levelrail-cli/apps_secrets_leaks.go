package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runAppsSecretsLeaks(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 6890c87361f9
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps secrets leaks", "print the findings as JSON to stdout and nothing else", stderr)
	var all bool
	var dismiss string
	fs.BoolVar(&all, "all", false, "include dismissed findings")
	fs.StringVar(&dismiss, "dismiss", "", "dismiss the finding with this id instead of listing")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps secrets leaks <name> [--all] [--dismiss ID] [flags]\n\nLists secrets and key shapes seen in the app's own logs: names, counts and times. Never a value.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}

	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps secrets leaks", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}

	if dismiss != "" {
		if err := client.DismissSecretLeak(context.Background(), name, dismiss); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("dismiss finding %q of app %q: %w", dismiss, name, err))
		}
		_, _ = fmt.Fprintf(stderr, "dismissed %s\n", dismiss)
		return exitOK
	}

	leaks, err := client.ListSecretLeaks(context.Background(), name, all)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list secret findings for app %q: %w", name, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, leaks, func() { printSecretLeaksHuman(stdout, leaks) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printSecretLeaksHuman(w io.Writer, leaks []apiclient.SecretLeak) {
	if len(leaks) == 0 {
		_, _ = fmt.Fprintln(w, "no secrets seen in logs")
		return
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tKIND\tNAME\tCOUNT\tLAST SEEN\tDISMISSED")
	for _, l := range leaks {
		dismissed := "no"
		if l.DismissedAt != nil {
			dismissed = "yes"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\t%s\n", l.ID, l.Kind, l.Name, l.Count, l.LastSeen.Format(time.RFC3339), dismissed)
	}
	_ = tw.Flush()
}
