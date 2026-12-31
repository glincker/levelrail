package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const domainsClientCertJSONUsage = "print the client certificate requirement as JSON to stdout and nothing else"

func domainsClientCertUsage(prog string) string {
	// ref: 02b2e17abb6b
	return fmt.Sprintf(`Usage:
  %[1]s domains client-cert get <app> <domain> [flags]                  show whether a client certificate is required
  %[1]s domains client-cert set <app> <domain> --ca-file ca.pem --confirm [flags] require one signed by this CA
  %[1]s domains client-cert clear <app> <domain> [flags]                stop requiring one

A visitor without a certificate signed by the CA is refused during the TLS
handshake. The CA file holds public certificates only; keep its private key
off this server. Automatic certificates then renew over HTTP-01 (port 80) or
DNS-01, not TLS-ALPN-01. The app's other addresses are not covered.

set needs --confirm because it turns on strict SNI for every domain on this
server: a request whose TLS server name differs from its Host header, or that
sends none (some outside proxies and health checks), is refused with 421.
`, prog)
}

func runDomainsClientCert(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, domainsClientCertUsage(prog))
		return exitUsage
	}
	verb := args[0]
	switch verb {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, domainsClientCertUsage(prog))
		return exitOK
	case "get", "set", "clear":
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown domains client-cert subcommand %q\n\n", prog, verb)
		_, _ = fmt.Fprint(stderr, domainsClientCertUsage(prog))
		return exitUsage
	}

	label := "domains client-cert " + verb
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, domainsClientCertJSONUsage, stderr)
	var caFile string
	var confirm bool
	if verb == "set" {
		fs.StringVar(&caFile, "ca-file", "", "PEM file with the CA certificate (public, no private key)")
		fs.BoolVar(&confirm, "confirm", false, "accept that every domain on this server gets strict SNI")
	}
	setUsage(fs, stderr, domainsClientCertUsage(prog)+"\nFlags:\n")
	client, appName, domain, jsonOut, of, exitCode, ok := domainWAFResolveArgs(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, label, stderr, lookupEnv)
	if !ok {
		return exitCode
	}

	var res apiclient.DomainClientCertResource
	var err error
	switch verb {
	case "get":
		res, err = client.GetDomainClientCert(context.Background(), appName, domain)
	case "clear":
		res, err = client.ClearDomainClientCert(context.Background(), appName, domain)
	case "set":
		if caFile == "" {
			_, _ = fmt.Fprintf(stderr, "%s: %s needs --ca-file\n", prog, label)
			return exitUsage
		}
		bundle, rerr := os.ReadFile(caFile) // #nosec G304 -- the operator names the file
		if rerr != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("read CA file: %w", rerr))
		}
		// Checked here too so a private key never leaves this machine.
		if strings.Contains(string(bundle), "PRIVATE KEY") {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s holds a private key; give only the CA certificate", caFile))
		}
		res, err = client.SetDomainClientCert(context.Background(), appName, domain, apiclient.SetDomainClientCertRequest{CAPEM: string(bundle), Confirm: confirm})
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s for domain %q: %w", label, domain, err))
	}
	return writeResult(stdout, stderr, of, res, func() { printDomainClientCertHuman(stdout, res) })
}

func printDomainClientCertHuman(out io.Writer, r apiclient.DomainClientCertResource) {
	state := "not required"
	switch {
	case r.Refused:
		state = "required, but the saved CA cannot be read so nobody gets in"
	case r.Required:
		state = "required"
	}
	_, _ = fmt.Fprintf(out, "domain:             %s\nclient_certificate: %s\n", r.Domain, state)
	if r.Pending {
		_, _ = fmt.Fprintln(out, "edge:               pending, saved but not applied yet")
	}
	for _, s := range r.Subjects {
		_, _ = fmt.Fprintf(out, "ca:                 %s\n", s)
	}
	if r.NotAfter != nil {
		_, _ = fmt.Fprintf(out, "ca_expires:         %s\n", r.NotAfter.UTC().Format(time.RFC3339))
	}
}
