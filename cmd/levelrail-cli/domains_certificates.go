package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
)

// Read-only: certificates are issued and renewed automatically by the embedded Caddy ingress.
func runDomainsCertificates(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return runListCommand(prog, args, stdout, stderr, lookupEnv, listCommandParams[[]certificateResource]{
		cmdLabel:  "domains certificates",
		jsonUsage: "print certificates as a JSON array to stdout and nothing else",
		usageText: domainsCertificatesUsage(prog),
		fetch:     func(c *Client, ctx context.Context) ([]certificateResource, error) { return c.ListCertificates(ctx) },
		errVerb:   "list certificates",
		print:     printCertificatesTable,
	})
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
