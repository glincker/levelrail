package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
	"time"
)

// runDomainsTLSCheck implements "domains tls-check <domain>".
func runDomainsTLSCheck(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: b16c8a55bd43
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "domains tls-check", "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s domains tls-check <domain> [flags]\n\nHandshakes the domain at TLS 1.0, 1.1, 1.2 and 1.3 and reports which are\naccepted, the cipher negotiated for each and the certificate chain served.\n", prog)
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "domains tls-check", "a domain", 1)
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.DomainTLSCheck(context.Background(), rest[0])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("tls-check %q: %w", rest[0], err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		if res.Note != "" {
			_, _ = fmt.Fprintln(stdout, res.Note)
			return
		}
		tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "VERSION\tACCEPTED\tCIPHER")
		for _, v := range res.Versions {
			state := "no"
			if v.Accepted {
				state = "yes"
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", v.Version, state, v.Cipher)
		}
		_ = tw.Flush()
		for i, c := range res.Chain {
			_, _ = fmt.Fprintf(stdout, "chain %d: %s (issuer %s, expires %s)\n", i, c.Subject, c.Issuer, c.NotAfter.UTC().Format(time.DateOnly))
		}
	})
}
