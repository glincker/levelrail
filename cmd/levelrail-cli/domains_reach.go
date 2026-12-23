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
`, prog)
}

func runDomainsReach(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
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

func reachSetFlags(fs *flag.FlagSet) (dryRun, yes *bool) {
	return fs.Bool("dry-run", false, "print the plan and change nothing"), fs.Bool("yes", false, "confirm leaving tunnel or tailnet mode")
}

func printDomainReach(out io.Writer, r apiclient.DomainReach) {
	_, _ = fmt.Fprintf(out, "%s: %s (%s, %s)\n", r.Domain, r.Mode, r.Source, r.Reason)
	if r.Suggestion != "" {
		_, _ = fmt.Fprintf(out, "suggested: %s\n", r.Suggestion)
	}
}
