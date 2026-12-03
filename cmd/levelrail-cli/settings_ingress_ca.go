package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runSettingsIngressCA implements "settings ingress ca": the public certificate
// of the server's own authority, to be trusted on a client machine.
func runSettingsIngressCA(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 7fb2827aed06
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "settings ingress ca", "print the certificate and fingerprint as JSON to stdout and nothing else", stderr)
	out := fs.String("out", "", "write the PEM certificate to this file instead of printing it")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s settings ingress ca [--out FILE] [flags]\n\nShows the public certificate of this server's own certificate authority and its\nSHA-256 fingerprint. Trust it on a machine only after the fingerprint matches the\none shown by setup-token on the server. It signs the certificates served on the\nserver's IP addresses (see settings runtime, ingress.ip_hosting). Needs a root\ntoken.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	res, err := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv).GetIngressCARoot(context.Background())
	if err == nil && *out != "" {
		err = os.WriteFile(*out, []byte(res.Certificate), 0o644) //nolint:gosec // a public certificate
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("ingress ca: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() { printIngressCAHuman(stdout, res, *out) })
}

func printIngressCAHuman(w io.Writer, r apiclient.IngressCARootResource, file string) {
	_, _ = fmt.Fprintf(w, "subject:     %s\nexpires:     %s\nfingerprint: %s (SHA-256)\n", r.Subject, r.NotAfter.Format(time.RFC3339), r.SHA256Fingerprint)
	if file != "" {
		_, _ = fmt.Fprintf(w, "saved:       %s\n", file)
		return
	}
	_, _ = fmt.Fprintf(w, "\n%s", r.Certificate)
}
