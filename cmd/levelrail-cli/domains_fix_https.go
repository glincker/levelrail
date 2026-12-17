package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runDomainsFixHTTPS implements "domains fix-https <domain>".
func runDomainsFixHTTPS(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: f14a990a18d1
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "domains fix-https", "print the findings as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s domains fix-https <domain> [flags]\n\nChecks every common cause of broken HTTPS for <domain> (DNS, ports 80 and 443,\nCAA, proxy, certificate authority errors, coverage and the served chain) and\nprints the command that fixes each problem. It changes nothing.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "domains fix-https", "a domain", 1)
	if !ok {
		return exitUsage
	}
	domain := strings.ToLower(rest[0])
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	rep, err := client.DomainHTTPSCheck(context.Background(), domain)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("check https for %q: %w", domain, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, rep, func() { printHTTPSCheck(stdout, rep) })
}

func printHTTPSCheck(out io.Writer, rep apiclient.HTTPSCheck) {
	_, _ = fmt.Fprintf(out, "%s: %s\n\n", rep.Domain, rep.Status)
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "SEVERITY\tCHECK\tMESSAGE")
	for _, f := range rep.Findings {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", f.Severity, f.Title, f.Message)
	}
	_ = tw.Flush()
	for _, f := range rep.Findings {
		if f.Fix == nil {
			continue
		}
		_, _ = fmt.Fprintf(out, "\nfix for %q: %s\n", f.Title, f.Fix.Label)
		if f.Fix.Record != "" {
			_, _ = fmt.Fprintf(out, "  enter: %s\n", f.Fix.Record)
		}
		if f.Fix.CLI != "" {
			_, _ = fmt.Fprintf(out, "  run: %s\n", f.Fix.CLI)
		}
	}
}
