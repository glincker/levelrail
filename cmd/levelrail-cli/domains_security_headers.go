package main

import (
	"context"
	"fmt"
	"io"
)

// runDomainsSecurityHeaders handles "domains security-headers <app> <domain>".
func runDomainsSecurityHeaders(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 37b9b1058f81
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help") {
		_, _ = fmt.Fprint(stdout, domainsSecurityHeadersUsage(prog))
		return exitOK
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "domains security-headers", "print the report as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, domainsSecurityHeadersUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "domains security-headers", "an app name and a domain", 2)
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.GetDomainSecurityHeaders(context.Background(), rest[0], rest[1])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("security headers for domain %q: %w", rest[1], err))
	}
	return writeResult(stdout, stderr, of, res, func() {
		if !res.Checked {
			_, _ = fmt.Fprintf(stdout, "%s could not be checked: %s\n", res.URL, res.Reason)
			return
		}
		_, _ = fmt.Fprintf(stdout, "%s answered %d\n", res.URL, res.Status)
		for _, h := range res.Headers {
			state := "present"
			if !h.Present {
				state = "missing"
			}
			_, _ = fmt.Fprintf(stdout, "  %-8s %s\n", state, h.Name)
			if h.Command != "" {
				_, _ = fmt.Fprintf(stdout, "           %s\n", h.Command)
			}
		}
	})
}

func domainsSecurityHeadersUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s domains security-headers <app> <domain>   list recommended security headers sent and missing

Requests https://<domain>/ and lists HSTS, Content-Security-Policy, X-Content-Type-Options,
X-Frame-Options, Referrer-Policy and Permissions-Policy. Each missing one comes with the command that
sets it. Nothing is changed; review a value before you apply it.
`, prog)
}
