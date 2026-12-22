package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runNodesProvidersReadiness(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 31c2c17ba3f6
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes providers readiness", "print the checks as JSON to stdout and nothing else", stderr)
	var provider, region string
	fs.StringVar(&provider, "provider", "", "provider plugin id (required, or pass it as the first argument)")
	fs.StringVar(&region, "region", "", "region to check (default: the provider's first region)")
	if len(args) > 0 && len(args[0]) > 0 && args[0][0] != '-' {
		provider, args = args[0], args[1:]
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if provider == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("a provider id is required"))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.GetNodeProviderReadiness(context.Background(), provider, region)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("provider %q readiness: %w", provider, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() { printAccountReadiness(stdout, res) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printAccountReadiness(out io.Writer, res apiclient.NodeProviderReadiness) {
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "CHECK\tSTATE\tFIX\tDETAIL")
	for _, c := range res.Checks {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", c.ID, c.State, c.Fix, c.Detail)
	}
	_ = tw.Flush()
	for _, c := range res.Checks {
		if c.Fix == "manual" && c.ManualURL != "" {
			_, _ = fmt.Fprintf(out, "%s: %s\n", c.ID, c.ManualURL)
		}
	}
}

func runNodesProvidersPrepare(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes providers prepare", "print the result as JSON to stdout and nothing else", stderr)
	var provider, region string
	var checks repeatFlag
	fs.StringVar(&provider, "provider", "", "provider plugin id (required, or pass it as the first argument)")
	fs.StringVar(&region, "region", "", "region to prepare (default: the provider's first region)")
	fs.Var(&checks, "check", "check id to prepare, repeat for more (required)")
	yes := fs.Bool("yes", false, "prepare without asking")
	if len(args) > 0 && len(args[0]) > 0 && args[0][0] != '-' {
		provider, args = args[0], args[1:]
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if provider == "" || len(checks) == 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("a provider id and at least one --check are required"))
	}
	q := fmt.Sprintf("Create the missing free resources for %s on %s", strings.Join(checks, ", "), provider)
	if err := confirmAction(stdinSource, stderr, q, *yes, "--yes"); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.PrepareNodeProviderReadiness(context.Background(), provider, region, checks)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("provider %q prepare: %w", provider, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		for _, r := range res.Results {
			_, _ = fmt.Fprintf(stdout, "%s: %s", r.CheckID, r.State)
			if len(r.CreatedIDs) > 0 {
				_, _ = fmt.Fprintf(stdout, " (created %s)", strings.Join(r.CreatedIDs, ", "))
			}
			_, _ = fmt.Fprintln(stdout)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
