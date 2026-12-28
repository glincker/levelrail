package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func printRepoIssue(w io.Writer, is apiclient.RepoIssue) {
	// ref: 7a9c1019fc31
	verb := "opened"
	if is.Existing {
		verb = "already open"
	}
	_, _ = fmt.Fprintf(w, "%s #%d %s\n", verb, is.Number, is.URL)
}

const confirmPublicUsage = "open the issue even if the repository is public or its visibility is unknown"

// runErrorsIssue is `apps errors issue <app> <fingerprint> [--confirm-public]`.
func runErrorsIssue(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps errors issue", "print the issue as JSON", stderr)
	confirmPublic := fs.Bool("confirm-public", false, confirmPublicUsage)
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() != 2 {
		return reportError(stdout, stderr, jsonOut, newValidationError("usage: apps errors issue <app> <fingerprint>"))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	is, err := client.OpenErrorIssue(context.Background(), fs.Arg(0), fs.Arg(1), *confirmPublic)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("open issue for %q: %w", fs.Arg(0), err))
	}
	return render(stdout, stderr, of, is, func() { printRepoIssue(stdout, is) })
}

// runIncidentsIssue is `incidents issue <id> --app <app> --item <n>`, items counted from 1.
func runIncidentsIssue(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "incidents issue", "print the issue as JSON", stderr)
	app := fs.String("app", "", "the app whose repository gets the issue (required)")
	item := fs.Int("item", 0, "which post-mortem action item, counted from 1 (required)")
	confirmPublic := fs.Bool("confirm-public", false, confirmPublicUsage)
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	id, ok := requireOneArg(fs, stderr, prog, "incidents issue", "incident id")
	if !ok {
		return exitUsage
	}
	if *app == "" || *item < 1 {
		return reportError(stdout, stderr, jsonOut, newValidationError("--app and --item (from 1) are required"))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	is, err := client.OpenActionItemIssue(context.Background(), id, *app, *item-1, *confirmPublic)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("open issue for incident %q: %w", id, err))
	}
	return render(stdout, stderr, of, is, func() { printRepoIssue(stdout, is) })
}
