package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runSecretsRequest(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 63db8e736942
	if len(args) > 0 {
		switch args[0] {
		case "create":
			return runSecretsRequestCreate(prog, args[1:], stdout, stderr, lookupEnv)
		case "list":
			return runSecretsRequestList(prog, args[1:], stdout, stderr, lookupEnv)
		case "revoke":
			return runSecretsRequestRevoke(prog, args[1:], stdout, stderr, lookupEnv)
		}
	}
	_, _ = fmt.Fprintf(stderr, "Usage:\n  %[1]s secrets request create <app> --field KEY... [--note TEXT] [--ttl 24h] [flags]\n  %[1]s secrets request list <app> [flags]\n  %[1]s secrets request revoke <app> ID [flags]\n", prog)
	return exitUsage
}

func runSecretsRequestCreate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "secrets request create", "print the result as JSON", stderr)
	var fields stringList
	var note, ttl string
	fs.Var(&fields, "field", "secret name to ask for, such as STRIPE_KEY (repeatable, required)")
	fs.StringVar(&note, "note", "", "a short note shown to the person who opens the link")
	fs.StringVar(&ttl, "ttl", "24h", "how long the link stays open, such as 6h or 2d (the server caps it)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s secrets request create <app> --field KEY... [--note TEXT] [--ttl 24h] [flags]\n\nCreates a single use link. Whoever opens it types the values, which are saved as the app's secrets. You never see them.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "secrets request create", "an app name", 1)
	if !ok {
		return exitUsage
	}
	if len(fields) == 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("give at least one --field"))
	}
	hours, err := parseShareTTLHours(ttl)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("%s", err.Error()))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	res, err := client.CreateSecretRequest(ctx, rest[0], apiclient.CreateSecretRequestRequest{Fields: fields, Note: note, TTLHours: hours})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("create secret request for %q: %w", rest[0], err))
	}
	view := struct {
		ID        string `json:"id"`
		URL       string `json:"url"`
		ExpiresAt string `json:"expires_at"`
	}{res.ID, client.PublicURL(ctx) + res.Path, res.ExpiresAt}
	if err := renderResult(stdout, of.Format, of.Query, view, func() {
		_, _ = fmt.Fprintf(stdout, "%s\nsend it to the person who has %s, it works once and expires %s (id %s)\n", view.URL, strings.Join(fields, ", "), view.ExpiresAt, view.ID)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func runSecretsRequestList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "secrets request list", "print the result as JSON", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s secrets request list <app> [flags]\n\nLists the app's open requests, names and dates only.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "secrets request list", "an app name", 1)
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.ListSecretRequests(context.Background(), rest[0])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list secret requests for %q: %w", rest[0], err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		if len(res.Items) == 0 {
			_, _ = fmt.Fprintln(stdout, "no open requests")
			return
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "ID\tFIELDS\tASKED BY\tEXPIRES")
		for _, s := range res.Items {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", s.ID, strings.Join(s.Fields, ","), s.RequestedBy, s.ExpiresAt)
		}
		_ = tw.Flush()
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func runSecretsRequestRevoke(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "secrets request revoke", "print the result as JSON", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s secrets request revoke <app> ID [flags]\n\nCloses a request so its link stops working.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "secrets request revoke", "an app name and a request id", 2)
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	if err := client.RevokeSecretRequest(context.Background(), rest[0], rest[1]); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("revoke secret request %q: %w", rest[1], err))
	}
	view := struct {
		ID      string `json:"id"`
		Revoked bool   `json:"revoked"`
	}{rest[1], true}
	if err := renderResult(stdout, of.Format, of.Query, view, func() {
		_, _ = fmt.Fprintf(stdout, "request %s closed\n", view.ID)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
