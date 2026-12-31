package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func signersUsage(prog string) string {
	// ref: c983b595d983
	return fmt.Sprintf(`Usage:
  %[1]s signers list
  %[1]s signers add (--key-file PUBKEY.pem | --issuer https://URL --subject IDENTITY)
  %[1]s signers remove LABEL
  %[1]s signers test --image NAME@sha256:DIGEST

Trusted signers for the require_image_signature policy rule. The list is shared by
every scope. Keys must be ECDSA public keys (PEM). Keyless identities are matched
exactly, so a pattern such as ".*" is refused. LABEL is the value list shows.
test reads the image signatures from its registry and prints which signer matched.
`, prog)
}

func runSigners(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return dispatchSub(prog, "signers", signersUsage, map[string]apiCmd{
		"list": signersListCommand(), "add": signersAddCommand(), "remove": signersRemoveCommand(), "test": signersTestCommand(),
	}, args, stdout, stderr, lookupEnv)
}

func signersListCommand() apiCmd {
	return apiCmd{label: "signers list", usage: signersUsage, run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
		res, err := c.ListTrustedSigners(ctx)
		return res, func(w io.Writer) { printSigners(w, res.Signers) }, err
	}}
}

func signersAddCommand() apiCmd {
	var keyFile, issuer, subject string
	return apiCmd{
		label: "signers add", usage: signersUsage,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&keyFile, "key-file", "", "PEM file with an ECDSA public key")
			fs.StringVar(&issuer, "issuer", "", "keyless OIDC issuer, an https URL")
			fs.StringVar(&subject, "subject", "", "keyless identity, matched exactly")
		},
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			req := apiclient.TrustedSignerAdd{Issuer: issuer, Subject: subject}
			if keyFile != "" {
				data, err := os.ReadFile(keyFile) //nolint:gosec // path is the operator's own flag
				if err != nil {
					return nil, nil, newValidationError("read --key-file: %v", err)
				}
				req.PublicKeyPEM = string(data)
			}
			if (keyFile == "") == (issuer == "" && subject == "") {
				return nil, nil, newValidationError("give --key-file, or --issuer with --subject")
			}
			res, err := c.AddTrustedSigner(ctx, req)
			return res, func(w io.Writer) { printSigners(w, res.Signers) }, err
		},
	}
}

func signersRemoveCommand() apiCmd {
	return apiCmd{label: "signers remove", usage: signersUsage, args: 1, run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
		err := c.RemoveTrustedSigner(ctx, pos[0])
		return map[string]string{"removed": pos[0]}, func(w io.Writer) { _, _ = fmt.Fprintf(w, "removed %s\n", pos[0]) }, err
	}}
}

func signersTestCommand() apiCmd {
	var image string
	return apiCmd{
		label: "signers test", usage: signersUsage,
		setup: func(fs *flag.FlagSet) { fs.StringVar(&image, "image", "", "image reference pinned by digest") },
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			if image == "" {
				return nil, nil, newValidationError("--image is required")
			}
			res, err := c.TestTrustedSigners(ctx, image)
			return res, func(w io.Writer) {
				_, _ = fmt.Fprintf(w, "%s: %s", res.Image, res.Verdict)
				if res.Signer != "" {
					_, _ = fmt.Fprintf(w, " (signer %s)", res.Signer)
				}
				if res.Reason != "" {
					_, _ = fmt.Fprintf(w, " (%s)", res.Reason)
				}
				_, _ = fmt.Fprintln(w)
			}, err
		},
	}
}

func printSigners(out io.Writer, list []apiclient.TrustedSigner) {
	if len(list) == 0 {
		_, _ = fmt.Fprintln(out, "no trusted signers")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "KIND\tLABEL\tISSUER\tSUBJECT")
	for _, s := range list {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", s.Kind, s.Label, s.Issuer, s.Subject)
	}
	_ = tw.Flush()
}
