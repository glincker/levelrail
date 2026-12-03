package main

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io"
	"os"
	"strings"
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
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s settings ingress ca [--out FILE] [flags]\n\nShows the root certificate of the authority this server made for the certificates\non its IP addresses (see settings runtime, ingress.ip_hosting), and its SHA-256\nfingerprint. The root is limited to those addresses. A browser warning page cannot\nbe used to check it: run this or setup-token on the server over SSH, and trust only\na copy whose fingerprint matches. When the served addresses change the server makes\na new root: fetch and trust it again, and remove the old one. Needs a root token.\n\nFlags:\n", prog)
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
	if addrs := permittedAddresses(r.Certificate); addrs != "" {
		_, _ = fmt.Fprintf(w, "addresses:   %s\nnote:        if the served addresses change, the server makes a new root that must be trusted again\n", addrs)
	}
	if file != "" {
		_, _ = fmt.Fprintf(w, "saved:       %s\n", file)
		return
	}
	_, _ = fmt.Fprintf(w, "\n%s", r.Certificate)
}

// permittedAddresses lists the IP addresses the root's name constraints allow.
func permittedAddresses(certPEM string) string {
	block, _ := pem.Decode([]byte(certPEM))
	if block == nil {
		return ""
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return ""
	}
	var out []string
	for _, n := range cert.PermittedIPRanges {
		out = append(out, n.IP.String())
	}
	return strings.Join(out, ", ")
}
