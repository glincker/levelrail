package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func domainsReachUsage(prog string) string {
	// ref: 2094d609229d
	return fmt.Sprintf(`usage:
  %[1]s domains reach show <domain> [flags]
  %[1]s domains reach set <domain> auto|direct|tunnel|tailnet|dns01 [--dry-run] [--yes] [flags]
  %[1]s domains reach check [flags]        ask from outside whether the public web ports answer
  %[1]s domains reach forwarding [flags]   port forwarding values to type into a router
`, prog)
}

func runDomainsReach(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 && (args[0] == "check" || args[0] == "forwarding") {
		return runDomainsReachPorts(prog, args[0], args[1:], stdout, stderr, lookupEnv)
	}
	if len(args) == 0 || (args[0] != "show" && args[0] != "set") {
		_, _ = fmt.Fprint(stderr, domainsReachUsage(prog))
		return exitUsage
	}
	verb, want := args[0], 1
	label, argsLabel := "domains reach "+verb, "a domain"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	var dryRun, yes *bool
	if verb == "set" {
		want, argsLabel = 2, "a domain and a mode"
		dryRun, yes = reachSetFlags(fs)
	}
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, domainsReachUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, label, argsLabel, want)
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx, domain := context.Background(), strings.ToLower(rest[0])

	var result any
	var show func()
	if verb == "show" {
		reach, err := client.GetDomainReach(ctx, domain)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("read reach mode: %w", err))
		}
		result, show = reach, func() { printDomainReach(stdout, reach) }
	} else {
		req := apiclient.DomainReachRequest{Mode: rest[1], DryRun: true}
		change, err := client.SetDomainReach(ctx, domain, req)
		if err == nil && !*dryRun {
			if change.ConfirmRequired && !*yes {
				_, _ = fmt.Fprintf(stderr, "plan: %s\nrerun with --yes to leave the private mode\n", change.Plan)
				return exitUsage
			}
			req.DryRun, req.Confirm = false, *yes
			change, err = client.SetDomainReach(ctx, domain, req)
		}
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("set reach mode: %w", err))
		}
		result, show = change, func() {
			printDomainReach(stdout, change.Reach)
			state := "applied"
			if !change.Applied {
				state = "not applied (dry run)"
			}
			_, _ = fmt.Fprintf(stdout, "plan: %s\n%s\n", change.Plan, state)
		}
	}
	if err := renderResult(stdout, of.Format, of.Query, result, show); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

// runDomainsReachPorts serves the two server-wide verbs, which take no domain.
func runDomainsReachPorts(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "domains reach " + verb
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, domainsReachUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if _, ok := requireArgs(fs, stderr, prog, label, "no arguments", 0); !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	var result any
	var show func()
	if verb == "check" {
		check, err := client.CheckIngressReach(context.Background())
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("check reach: %w", err))
		}
		result, show = check, func() { printReachCheck(stdout, check) }
	} else {
		fwd, err := client.GetIngressForwarding(context.Background())
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("read forwarding values: %w", err))
		}
		result, show = fwd, func() { printForwarding(stdout, fwd) }
	}
	if err := renderResult(stdout, of.Format, of.Query, result, show); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printReachCheck(out io.Writer, c apiclient.ReachCheck) {
	if !c.Configured {
		_, _ = fmt.Fprintln(out, "no reachability service is configured, ports were not checked")
	}
	for _, p := range c.Ports {
		_, _ = fmt.Fprintf(out, "port %d: %s\n", p.Port, p.Result)
	}
	if c.Error != "" {
		_, _ = fmt.Fprintf(out, "check failed: %s\n", c.Error)
	}
}

func printForwarding(out io.Writer, f apiclient.IngressForwarding) {
	for _, r := range f.Rows {
		addr := r.InternalAddress
		if addr == "" {
			addr = "<this server's LAN address>"
		}
		_, _ = fmt.Fprintf(out, "%s: %s %d -> %s:%d\n", r.Name, r.Protocol, r.ExternalPort, addr, r.InternalPort)
	}
}

func reachSetFlags(fs *flag.FlagSet) (dryRun, yes *bool) {
	return fs.Bool("dry-run", false, "print the plan and change nothing"), fs.Bool("yes", false, "confirm leaving tunnel or tailnet mode")
}

// reachReasonNotes explain the reason codes whose names are not enough on their own.
var reachReasonNotes = map[string]string{
	"behind_nat_dns_provider":        "DNS-01 chosen: this server is behind NAT and your DNS provider manages the zone",
	"ports_unreachable_dns_provider": "DNS-01 chosen: the certificate authority could not connect and your DNS provider manages the zone",
	"dns01_failed":                   "DNS-01 was tried and failed, so HTTP-01 is used; choose auto to detect again or dns01 to insist",
}

func printDomainReach(out io.Writer, r apiclient.DomainReach) {
	_, _ = fmt.Fprintf(out, "%s: %s (%s, %s)\n", r.Domain, r.Mode, r.Source, r.Reason)
	if note := reachReasonNotes[r.Reason]; note != "" {
		_, _ = fmt.Fprintln(out, note)
	}
	if r.Suggestion != "" {
		_, _ = fmt.Fprintf(out, "suggested: %s\n", r.Suggestion)
	}
}
