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
	var o leakReplaceOpts
	var timeout string
	fs.StringVar(&o.finding, "replace", "", "replace the leaked secret of the finding with this id, restart the app and dismiss the finding once it is healthy")
	fs.StringVar(&o.valueFile, "value-file", "", `with --replace, file holding the new value, or "-" for stdin. Never pass a value as an argument`)
	fs.BoolVar(&o.generate, "generate", false, "with --replace, let the server generate a random value (not for a key another company issued)")
	fs.BoolVar(&o.yes, "yes", false, "with --replace, skip the confirmation")
	fs.StringVar(&timeout, "timeout", "", "with --replace, how long to wait for a healthy restart (default "+envRestartWaitTimeout+", then 10m)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps secrets leaks <name> [--all] [--dismiss ID] [flags]\n  %s apps secrets leaks <name> --replace ID (--value-file PATH|- | --generate) [--yes] [--timeout D] [--dry-run] [flags]\n\nLists secrets and key shapes seen in the app's own logs: names, counts and times. Never a value.\n\n--replace stores a new value, restarts the app and dismisses the finding only when the restart is healthy.\nThe old value stays readable as <KEY>_PREVIOUS for the grace window, and must still be revoked at its issuer.\n\nFlags:\n", prog, prog)
		fs.PrintDefaults()
	}

	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps secrets leaks", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}

	if o.finding == "" && (o.valueFile != "" || o.generate || o.yes || timeout != "") {
		return reportError(stdout, stderr, jsonOut, newValidationError("--value-file, --generate, --yes and --timeout need --replace ID"))
	}
	if o.finding != "" {
		if dismiss != "" || all {
			return reportError(stdout, stderr, jsonOut, newValidationError("--replace cannot be combined with --dismiss or --all"))
		}
		o.timeout = envDurationOr(lookupEnv, envRestartWaitTimeout, 10*time.Minute)
		if timeout != "" {
			d, err := parseDurationOrZero(timeout)
			if err != nil {
				return reportError(stdout, stderr, jsonOut, newValidationError("--timeout must be a valid positive duration, got %q", timeout))
			}
			o.timeout = d
		}
		return runLeakReplace(client, prog, name, o, stdout, stderr, jsonOut, of)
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
	if err := renderResult(stdout, of.Format, of.Query, leaks, func() {
		next := func(apiclient.SecretLeak) string { return "-" }
		if len(leaks) > 0 {
			// The hint is extra: a caller who may not read the app's secret names still gets the list.
			if src, err := loadLeakSources(context.Background(), client, prog, name); err == nil {
				next = func(l apiclient.SecretLeak) string { return src.next(context.Background(), l) }
			}
		}
		printSecretLeaksHuman(stdout, leaks, next)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printSecretLeaksHuman(w io.Writer, leaks []apiclient.SecretLeak, next func(apiclient.SecretLeak) string) {
	if len(leaks) == 0 {
		_, _ = fmt.Fprintln(w, "no secrets seen in logs")
		return
	}
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tKIND\tNAME\tCOUNT\tLAST SEEN\tDISMISSED\tNEXT")
	for _, l := range leaks {
		dismissed := "no"
		if l.DismissedAt != nil {
			dismissed = "yes"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\t%s\t%s\n", l.ID, l.Kind, l.Name, l.Count, l.LastSeen.Format(time.RFC3339), dismissed, next(l))
	}
	_ = tw.Flush()
}
