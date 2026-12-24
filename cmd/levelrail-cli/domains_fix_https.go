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
	applyID := fs.String("apply", "", "apply the fix for one check id, after showing what will be written")
	yes := fs.Bool("yes", false, "with --apply, do not ask for confirmation")
	otp := fs.String("otp", "", "authenticator code, needed when --apply changes the Cloudflare SSL mode")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s domains fix-https <domain> [flags]\n\nChecks every common cause of broken HTTPS for <domain> (DNS, ports 80 and 443,\nCAA, proxy, certificate authority errors, coverage and the served chain) and\nprints the command that fixes each problem. It changes nothing unless --apply\nnames a check that can be fixed in place.\n\nFlags:\n", prog)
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
	if *applyID != "" {
		fix, found := findHTTPSFix(rep, *applyID)
		if !found {
			return reportError(stdout, stderr, jsonOut, newValidationError("no fix %q can be applied for %s, run without --apply to list them", *applyID, domain))
		}
		printHTTPSWrite(stderr, fix)
		if err := confirmAction(stdinSource, stderr, httpsWriteQuestion(fix), *yes, "--yes"); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		if err := client.ApplyHTTPSFix(apiclient.WithStepUpOTP(context.Background(), *otp), fix); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("apply %q: %w", *applyID, stepUpHint(err)))
		}
		if rep, err = client.DomainHTTPSCheck(context.Background(), domain); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("applied, but checking %q again failed: %w", domain, err))
		}
	}
	return writeScheduledTaskResult(stdout, stderr, of, rep, func() { printHTTPSCheck(stdout, rep) })
}

// findHTTPSFix matches a check id or fix id. An own certificate needs files, so it is never applied here.
func findHTTPSFix(rep apiclient.HTTPSCheck, id string) (apiclient.HTTPSFix, bool) {
	for _, f := range rep.Findings {
		if f.Fix != nil && f.Fix.API != "" && f.Fix.ID != "use_own_certificate" && (f.ID == id || f.Fix.ID == id) {
			return *f.Fix, true
		}
	}
	return apiclient.HTTPSFix{}, false
}

// httpsWriteQuestion names the zone and hosts when the fix reaches past the checked domain.
func httpsWriteQuestion(fix apiclient.HTTPSFix) string {
	if fix.Zone == "" {
		return fix.Label
	}
	return fmt.Sprintf("%s for the whole zone %s, affecting %s", fix.Label, fix.Zone, strings.Join(fix.Hosts, ", "))
}

func printHTTPSWrite(out io.Writer, fix apiclient.HTTPSFix) {
	_, _ = fmt.Fprintf(out, "request: %s\n", fix.API)
	if fix.Zone != "" {
		_, _ = fmt.Fprintf(out, "zone: %s\naffects: %s\n", fix.Zone, strings.Join(fix.Hosts, ", "))
	}
	if fix.Record != "" {
		_, _ = fmt.Fprintf(out, "write: %s\n", fix.Record)
	}
	if fix.Replaces != "" {
		_, _ = fmt.Fprintf(out, "replaces: %s\n", fix.Replaces)
	}
	if len(fix.Body) > 0 {
		_, _ = fmt.Fprintf(out, "body: %s\n", fix.Body)
	}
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
		if f.Fix.API != "" && f.Fix.ID != "use_own_certificate" {
			_, _ = fmt.Fprintf(out, "  apply: domains fix-https %s --apply %s\n", rep.Domain, f.ID)
		}
		if f.Fix.CLI != "" {
			_, _ = fmt.Fprintf(out, "  run: %s\n", f.Fix.CLI)
		}
	}
}
