package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// domainsWAFJSONUsage is every domains waf subcommand's --json flag
// description: identical across get/set/clear since each returns the
// same WAF/rate-limit-state shape.
const domainsWAFJSONUsage = "print the waf/rate-limit state as JSON to stdout and nothing else"

// runDomainsWAF dispatches "domains waf <verb> [flags]" to one of
// get/set/clear, mirroring runDomainsMaintenance's own top-level
// dispatch shape for a different per-domain toggle.
func runDomainsWAF(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, domainsWAFUsage(prog))
		return exitUsage
	}

	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, domainsWAFUsage(prog))
		return exitOK
	case "get":
		return runDomainsWAFGet(prog, args[1:], stdout, stderr, lookupEnv)
	case "set":
		return runDomainsWAFSet(prog, args[1:], stdout, stderr, lookupEnv)
	case "clear":
		return runDomainsWAFClear(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown domains waf subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, domainsWAFUsage(prog))
		return exitUsage
	}
}

func domainsWAFUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s domains waf get <app> <domain> [flags]     show a domain's WAF and rate-limit state
  %[1]s domains waf set <app> <domain> [flags]     enable/configure the WAF and/or rate limiting
  %[1]s domains waf clear <app> <domain> [flags]   turn both off, reverting to unfiltered routing

Opt-in per-domain Web Application Firewall (OWASP Coraza, running the
stock OWASP Core Rule Set) and rate limiting, both enforced by the
embedded Caddy ingress on the next reconcile pass, no separate
container or service. --mode defaults to "detect" (CRS runs and logs
matches but never rejects a request) rather than "block": see
docs/domains-and-ingress.md for why detection-only is the recommended
first-enable default. <domain> must already be one of <app>'s
configured domains (see "%[1]s apps get <app>" or "%[1]s domains list").

Run "%[1]s domains waf <subcommand> -h" for a subcommand's own flags.
`, prog)
}

// domainWAFResolveArgs runs the shared parse, require and client setup for domains waf subcommands. fs must already hold their flags.
func domainWAFResolveArgs(
	fs *flag.FlagSet, args []string, ptrs apiFlagPtrs,
	prog, cmdLabel string, stderr io.Writer, lookupEnv func(string) (string, bool),
) (client *Client, appName, domain string, jsonOut bool, of outputFlags, exitCode int, ok bool) {
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, ptrs, prog, stderr)
	if !ok {
		return nil, "", "", false, outputFlags{}, exitCode, false
	}

	rest, argsOK := requireArgs(fs, stderr, prog, cmdLabel, "an app name and a domain", 2)
	if !argsOK {
		return nil, "", "", false, outputFlags{}, exitUsage, false
	}

	client = apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	return client, rest[0], rest[1], jsonOut, of, 0, true
}

func runDomainsWAFGet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "domains waf get", domainsWAFJSONUsage, stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s domains waf get <app> <domain> [flags]\n\nShows a domain's currently configured WAF and rate-limit state.\n\nFlags:\n", prog))

	client, appName, domain, jsonOut, of, exitCode, ok := domainWAFResolveArgs(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, "domains waf get", stderr, lookupEnv)
	if !ok {
		return exitCode
	}

	w, err := client.GetDomainWAF(context.Background(), appName, domain)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get waf state for domain %q: %w", domain, err))
	}

	return writeResult(stdout, stderr, of, w, func() { printDomainWAFHuman(stdout, w) })
}

func runDomainsWAFSet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "domains waf set", domainsWAFJSONUsage, stderr)
	var wafFlag bool
	var modeFlag string
	var rpsFlag, burstFlag int
	var excludeFlag string
	fs.StringVar(&excludeFlag, "exclude-rules", "", `rule ids not applied on this domain, comma separated; "" removes all exclusions`)
	fs.BoolVar(&wafFlag, "waf", false, "enable the OWASP Coraza WAF for this domain")
	fs.StringVar(&modeFlag, "mode", "detect", `WAF mode: "detect" (log only) or "block" (reject matching requests)`)
	fs.IntVar(&rpsFlag, "rps", 0, "sustained requests-per-second cap per client IP (0 disables rate limiting)")
	fs.IntVar(&burstFlag, "burst", 0, "short-window (1s) burst cap per client IP; values <= rps add no extra allowance")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s domains waf set <app> <domain> [flags]\n\nConfigures the WAF and/or rate limiting for <domain>. Flags not passed keep their saved value.\n\nFlags:\n", prog))

	client, appName, domain, jsonOut, of, exitCode, ok := domainWAFResolveArgs(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, "domains waf set", stderr, lookupEnv)
	if !ok {
		return exitCode
	}

	var excluded *[]int
	if flagWasSet(fs, "exclude-rules") {
		ids, perr := parseRuleIDs(excludeFlag)
		if perr != nil {
			_, _ = fmt.Fprintln(stderr, perr)
			return exitUsage
		}
		excluded = &ids
	}

	// The PUT replaces every setting, so keep the ones not passed.
	if !flagWasSet(fs, "waf") || !flagWasSet(fs, "mode") || !flagWasSet(fs, "rps") || !flagWasSet(fs, "burst") {
		stored, gerr := client.GetDomainWAF(context.Background(), appName, domain)
		if gerr != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("get waf state for domain %q: %w", domain, gerr))
		}
		if !flagWasSet(fs, "waf") {
			wafFlag = stored.WAFEnabled
		}
		if !flagWasSet(fs, "mode") && stored.WAFMode != "" {
			modeFlag = stored.WAFMode
		}
		if !flagWasSet(fs, "rps") {
			rpsFlag = stored.RateLimitRPS
		}
		if !flagWasSet(fs, "burst") {
			burstFlag = stored.RateLimitBurst
		}
	}

	w, err := client.SetDomainWAF(context.Background(), appName, domain, setDomainWAFRequest{
		WAFEnabled:     wafFlag,
		WAFMode:        modeFlag,
		RateLimitRPS:   rpsFlag,
		RateLimitBurst: burstFlag,

		ExcludedRuleIDs: excluded,
	})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("set waf state for domain %q: %w", domain, err))
	}

	return writeResult(stdout, stderr, of, w, func() { printDomainWAFHuman(stdout, w) })
}

func runDomainsWAFClear(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "domains waf clear", domainsWAFJSONUsage, stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s domains waf clear <app> <domain> [flags]\n\nTurns off both the WAF and rate limiting for <domain>.\n\nFlags:\n", prog))

	client, appName, domain, jsonOut, of, exitCode, ok := domainWAFResolveArgs(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, "domains waf clear", stderr, lookupEnv)
	if !ok {
		return exitCode
	}

	w, err := client.ClearDomainWAF(context.Background(), appName, domain)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("clear waf state for domain %q: %w", domain, err))
	}

	return writeResult(stdout, stderr, of, w, func() {
		_, _ = fmt.Fprintf(stdout, "waf and rate limiting disabled for domain %q\n", domain)
	})
}

func parseRuleIDs(raw string) ([]int, error) {
	ids := []int{}
	for _, part := range strings.Split(raw, ",") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		n, err := strconv.Atoi(part)
		if err != nil || n <= 0 {
			return nil, fmt.Errorf("invalid rule id %q, want a positive number such as 942100", part)
		}
		ids = append(ids, n)
	}
	return ids, nil
}

func printDomainWAFHuman(out io.Writer, w domainWAFResource) {
	wafStatus := "disabled"
	if w.WAFEnabled {
		wafStatus = fmt.Sprintf("enabled (%s)", w.WAFMode)
	}
	rateLimitStatus := "disabled"
	if w.RateLimitEnabled {
		rateLimitStatus = fmt.Sprintf("%d req/s, burst %d", w.RateLimitRPS, w.RateLimitBurst)
	}
	_, _ = fmt.Fprintf(out, "domain:      %s\nwaf:         %s\nrate_limit:  %s\n", w.Domain, wafStatus, rateLimitStatus)
	if len(w.ExcludedRuleIDs) > 0 {
		_, _ = fmt.Fprintf(out, "excluded:    %v\n", w.ExcludedRuleIDs)
	}
}
