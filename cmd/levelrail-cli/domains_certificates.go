package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

// Read-only: certificates are issued and renewed automatically by the embedded Caddy ingress.
func runDomainsCertificates(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "domains certificates", "print certificates as a JSON array to stdout and nothing else", stderr)
	within := fs.String("fail-expiring-within", "", "exit 1 when a certificate expires within this `duration` (for example 14d or 72h)")
	setUsage(fs, stderr, domainsCertificatesUsage(prog))

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	window, err := parseExpiryWindow(*within)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("--fail-expiring-within must be a positive duration like 14d or 72h, got %q", *within))
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	certs, err := client.ListCertificates(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list certificates: %w", err))
	}
	code := writeResult(stdout, stderr, of, certs, func() { printCertificatesTable(stdout, certs) })
	if code != exitOK || window == 0 {
		return code
	}
	deadline := time.Now().Add(window)
	for _, c := range certs {
		if c.NotAfter.Before(deadline) {
			return exitCheckFailed
		}
	}
	return exitOK
}

// parseExpiryWindow accepts Go durations plus whole days ("14d"); empty means no gate.
func parseExpiryWindow(raw string) (time.Duration, error) {
	if raw == "" {
		return 0, nil
	}
	var d time.Duration
	var err error
	if days, ok := strings.CutSuffix(raw, "d"); ok {
		var n int
		n, err = strconv.Atoi(days)
		d = time.Duration(n) * 24 * time.Hour
	} else {
		d, err = time.ParseDuration(raw)
	}
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("invalid duration %q", raw)
	}
	return d, nil
}

// printCertificatesTable prints a compact, aligned table, the same shape
// printDomainsTable already establishes for this file's sibling command.
func printCertificatesTable(out io.Writer, certs []certificateResource) {
	if len(certs) == 0 {
		_, _ = fmt.Fprintln(out, "no certificates")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "DOMAIN\tOWNER\tSTATUS\tRENEWAL\tOCSP\tISSUER\tNOT_AFTER")
	for _, c := range certs {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", c.Domain, c.TLSOwner, c.Status, c.Renewal, ocspCell(c.OCSPStatus), c.Issuer, c.NotAfter.Format("2006-01-02T15:04:05Z07:00"))
	}
	_ = tw.Flush()
	for _, c := range certs {
		if r := c.LastRenewal; r != nil && (r.Result == "failed" || r.Error != "") {
			_, _ = fmt.Fprintf(out, "%s: renewal failed %s: %s\n", c.Domain, r.At.Format(time.RFC3339), orDash(r.Error))
		}
	}
}

// ocspCell shows "-" when the server reports no OCSP state (older control plane).
func ocspCell(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func domainsCertificatesUsage(prog string) string {
	return fmt.Sprintf("Usage:\n  %s domains certificates [flags]\n\nLists every certificate currently in this control plane's certmagic\nstorage, healthy or not, so expiry can be checked or scripted. Owner says who terminates TLS (acme, internal, proxy or custom; a proxy\nowned row is the certificate the proxy serves). Status is\n\"healthy\", \"expiring_soon\", or \"expired\".\nRenewal is \"ok\" or \"stalled\" (expired, or expiring with no renewal past the\nstalled threshold).\nOcsp is the stapled revocation state: good, revoked, stale, unknown,\nno_staple or no_responder (the CA publishes none, which is normal).\n\nFlags:\n", prog)
}
