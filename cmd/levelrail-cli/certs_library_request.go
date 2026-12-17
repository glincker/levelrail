package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

const certsLibraryRequestUsage = `Usage:
  %[1]s certs library request create --san <name> [--san <name>] [--key ecdsa-p256|rsa2048|rsa3072] [flags]
  %[1]s certs library request list [flags]
  %[1]s certs library request csr <id> [--out <file>] [flags]
  %[1]s certs library request complete <id> --cert-file <pem> [--chain-file <pem>] [flags]
  %[1]s certs library request cancel <id> [flags]
  %[1]s certs library request delete <id> [flags]

Ask your company CA for a certificate. The private key is generated on the server and stays
there; you send the CA the CSR and upload the certificate it signs. Needs the root ability.
A pending request expires after tls.library.request_ttl_days; delete removes a cancelled or
expired one.
`

type certsLibraryRequestOpts struct {
	sans                     stringList
	name, key, org, orgUnit  string
	out, certFile, chainFile string
}

func runCertsLibraryRequest(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: dd84eb444411
	if len(args) == 0 {
		_, _ = fmt.Fprintf(stderr, certsLibraryRequestUsage, prog)
		return exitUsage
	}
	switch args[0] {
	case "create", "list", "csr", "complete", "cancel", "delete":
	default:
		_, _ = fmt.Fprintf(stderr, certsLibraryRequestUsage, prog)
		return exitUsage
	}
	verb := args[0]
	var o certsLibraryRequestOpts
	flagHelp := map[string]string{
		"create": "  --san string         DNS name the certificate must cover, repeatable (required)\n" +
			"  --name string        display name (default: the first --san)\n" +
			"  --key string         ecdsa-p256 (default), rsa2048 or rsa3072\n" +
			"  --org string         organization in the CSR subject\n" +
			"  --org-unit string    organizational unit in the CSR subject\n",
		"csr": "  --out string         write the CSR to this file instead of stdout\n",
		"complete": "  --cert-file string   signed PEM certificate, optionally followed by its chain (required)\n" +
			"  --chain-file string  PEM intermediate certificates\n",
	}[verb]
	usage := fmt.Sprintf(certsLibraryRequestUsage, prog) + "\nFlags:\n" + flagHelp + commonFlagsHelp
	c, code, ok := parseCLICall(prog, "certs library request "+verb, usage, args[1:], stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		switch verb {
		case "create":
			fs.Var(&o.sans, "san", "DNS name, repeatable")
			fs.StringVar(&o.name, "name", "", "display name")
			fs.StringVar(&o.key, "key", "", "key algorithm")
			fs.StringVar(&o.org, "org", "", "organization")
			fs.StringVar(&o.orgUnit, "org-unit", "", "organizational unit")
		case "csr":
			fs.StringVar(&o.out, "out", "", "output file")
		case "complete":
			fs.StringVar(&o.certFile, "cert-file", "", "signed certificate file")
			fs.StringVar(&o.chainFile, "chain-file", "", "PEM chain file")
		}
	})
	if !ok {
		return code
	}
	ctx := context.Background()
	switch verb {
	case "create":
		return certsLibraryRequestCreate(ctx, c, o)
	case "list":
		return certsLibraryRequestList(ctx, c)
	}
	if c.fs.NArg() != 1 {
		return c.invalid("certs library request %s needs one <id>", verb)
	}
	id := c.fs.Arg(0)
	switch verb {
	case "csr":
		return certsLibraryRequestCSR(ctx, c, id, o.out)
	case "complete":
		return certsLibraryRequestComplete(ctx, c, id, o)
	case "delete":
		return certsLibraryRequestDelete(ctx, c, id)
	}
	if err := c.client.CancelTLSLibraryRequest(ctx, id); err != nil {
		return c.fail(fmt.Errorf("cancel request: %w", err))
	}
	return c.render(map[string]string{"cancelled": id}, func() {
		_, _ = fmt.Fprintf(c.stdout, "cancelled %s and erased its private key\n", id)
	})
}

func certsLibraryRequestDelete(ctx context.Context, c cliCall, id string) int {
	if err := c.client.DeleteTLSLibraryRequest(ctx, id); err != nil {
		return c.fail(fmt.Errorf("delete request: %w", err))
	}
	return c.render(map[string]string{"deleted": id}, func() { _, _ = fmt.Fprintf(c.stdout, "deleted %s\n", id) })
}

func certsLibraryRequestCreate(ctx context.Context, c cliCall, o certsLibraryRequestOpts) int {
	if len(o.sans) == 0 {
		return c.invalid("--san is required")
	}
	res, err := c.client.CreateTLSLibraryRequest(ctx, apiclient.TLSLibraryRequestCreate{
		Name: o.name, SANs: o.sans, KeyAlgorithm: o.key, Organization: o.org, OrgUnit: o.orgUnit})
	if err != nil {
		return c.fail(fmt.Errorf("create request: %w", err))
	}
	return c.render(res, func() {
		_, _ = fmt.Fprintf(c.stdout, "request %s for %s\nSend this CSR to your CA, then run: certs library request complete %s --cert-file <pem>\n\n%s",
			res.ID, strings.Join(res.SANs, ", "), res.ID, res.CSRPEM)
	})
}

func certsLibraryRequestList(ctx context.Context, c cliCall) int {
	res, err := c.client.ListTLSLibraryRequests(ctx)
	if err != nil {
		return c.fail(fmt.Errorf("list requests: %w", err))
	}
	return c.render(res, func() {
		if len(res.Items) == 0 {
			_, _ = fmt.Fprintln(c.stdout, "no certificate requests")
			return
		}
		for _, r := range res.Items {
			_, _ = fmt.Fprintf(c.stdout, "%s  %-9s  %-10s  %s\n", r.ID, r.Status, r.KeyAlgorithm, strings.Join(r.SANs, ", "))
		}
	})
}

func certsLibraryRequestCSR(ctx context.Context, c cliCall, id, out string) int {
	csr, err := c.client.TLSLibraryRequestCSR(ctx, id)
	if err != nil {
		return c.fail(fmt.Errorf("get CSR: %w", err))
	}
	if out == "" {
		return c.render(map[string]string{"csr_pem": string(csr)}, func() { _, _ = c.stdout.Write(csr) })
	}
	if err := os.WriteFile(out, csr, 0o644); err != nil { //nolint:gosec // a CSR is public and meant to be shared
		return c.fail(fmt.Errorf("write %s: %w", out, err))
	}
	return c.render(map[string]string{"written": out}, func() { _, _ = fmt.Fprintf(c.stdout, "wrote %s\n", out) })
}

func certsLibraryRequestComplete(ctx context.Context, c cliCall, id string, o certsLibraryRequestOpts) int {
	if o.certFile == "" {
		return c.invalid("--cert-file is required")
	}
	var cert, chain string
	for _, f := range []struct {
		path string
		dst  *string
	}{{o.certFile, &cert}, {o.chainFile, &chain}} {
		if f.path == "" {
			continue
		}
		b, err := os.ReadFile(f.path) //nolint:gosec // the operator names the files to upload
		if err != nil {
			return c.invalid("read %s: %v", f.path, err)
		}
		*f.dst = string(b)
	}
	res, err := c.client.CompleteTLSLibraryRequest(ctx, id, cert, chain)
	if err != nil {
		return c.fail(fmt.Errorf("complete request: %w", err))
	}
	return c.render(res, func() { printLibraryCert(c.stdout, res) })
}
