package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
)

func runDomainsList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "domains list", "print domains as a JSON array to stdout and nothing else", stderr)
	lo := registerListOpts(fs)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, domainsListUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	domains, err := client.ListDomains(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list domains: %w", err))
	}
	domains = applyListOpts(domains, lo)

	if err := renderResult(stdout, of.Format, of.Query, domains, func() { printDomainsTable(stdout, domains) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

// printDomainsTable prints a compact, aligned table of domains, the
// same shape output.go's own printAppsTable/printDatabasesTable already
// establish.
func printDomainsTable(out io.Writer, domains []domainResource) {
	if len(domains) == 0 {
		_, _ = fmt.Fprintln(out, emptyHint("domains", "domains --help"))
		return
	}
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "DOMAIN\tSERVICE\tSOURCE\tCERT\tURL")
	for _, d := range domains {
		source, service := "configured", d.ServiceName
		if d.Automatic {
			source = "automatic"
		}
		if d.Kind == "standalone" {
			source, service = "standalone", "-> "+d.Target
		}
		link := d.ReachableURL
		if link == "" && d.ReachableReason != "" {
			link = "(" + d.ReachableReason + ")"
		}
		if d.Fallback {
			link = "(untrusted fallback certificate, run domains tls-cert renew) " + link
		}
		if len(d.Issues) > 0 {
			link = "(" + d.Issues[0].Severity + ": " + d.Issues[0].Message + ")"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", d.Domain, service, source, domainListCert(d), link)
	}
	_ = tw.Flush()
}

func domainsListUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s domains list [flags]

Lists every service_domains row across every app in one call.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print domains as a JSON array to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

// domainListCert reports the certificate state the API exposes: failed
// when the CA refused, issued or internal once a certificate covers the host, else pending.
func domainListCert(d domainResource) string {
	switch {
	case d.ACMEFailure != nil:
		return "failed"
	case d.TLSDaysLeft != nil:
		if *d.TLSDaysLeft < 0 {
			return "expired"
		}
		if d.TLSOwner == "internal" {
			return "internal (untrusted)"
		}
		return "issued"
	case d.Kind == "standalone" && d.TLSOwner == "":
		return "-"
	default:
		return "pending"
	}
}
