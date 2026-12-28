package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runDomainsOpenPorts implements "domains open-ports <domain>".
func runDomainsOpenPorts(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 4fdc5c00f239
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "domains open-ports", "print the plan as JSON to stdout and nothing else", stderr)
	apply := fs.Bool("apply", false, "add the missing rules, after showing them")
	yes := fs.Bool("yes", false, "with --apply, do not ask for confirmation")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s domains open-ports <domain> [flags]\n\nShows which inbound port 80 and 443 rules the connected cloud firewall of this\nserver lacks. It changes nothing without --apply.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "domains open-ports", "a domain", 1)
	if !ok {
		return exitUsage
	}
	domain := strings.ToLower(rest[0])
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	fix, err := client.DomainFirewallPlan(context.Background(), domain)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("check the cloud firewall for %q: %w", domain, err))
	}
	if *apply && fix.Status == "missing" {
		printFirewallFix(stderr, fix)
		if err := confirmAction(stdinSource, stderr, "Add these rules", *yes, "--yes"); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		if fix, err = client.ApplyDomainFirewallFix(context.Background(), domain, fix); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("open ports for %q: %w", domain, err))
		}
	}
	return writeScheduledTaskResult(stdout, stderr, of, fix, func() { printFirewallFix(stdout, fix) })
}

func printFirewallFix(out io.Writer, fix apiclient.DomainFirewallFix) {
	switch fix.Status {
	case "no_cloud_server":
		_, _ = fmt.Fprintln(out, "no connected cloud account has a server with this address")
	case "no_firewall":
		_, _ = fmt.Fprintf(out, "%s has no %s cloud firewall, nothing blocks it there\n", fix.ServerName, fix.Provider)
	case "already_open":
		_, _ = fmt.Fprintf(out, "%s already allows ports 80 and 443\n", fix.FirewallName)
	default:
		verb := "missing"
		if fix.Applied {
			verb = "added"
		}
		_, _ = fmt.Fprintf(out, "%s firewall %s (applies to %d): %s inbound tcp %v from anywhere\n", fix.Provider, fix.FirewallName, fix.SharedWith, verb, fix.Missing)
	}
	if len(fix.Unread) > 0 {
		_, _ = fmt.Fprintf(out, "could not read: %s\n", strings.Join(fix.Unread, ", "))
	}
}
