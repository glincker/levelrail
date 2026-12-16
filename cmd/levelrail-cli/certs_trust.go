package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const certsTrustUsage = `Usage:
  %[1]s certs trust list [flags]
  %[1]s certs trust add --file <pem> [--name <name>] [--dry-run] [flags]
  %[1]s certs trust remove <id> [flags]
  %[1]s certs trust bundle [--out <file>] [flags]

Your own root CA certificates, trusted in addition to the system roots. list, add and remove need
the root ability; bundle needs read:sensitive.
`

func runCertsTrust(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: a5db9b802d0b
	if len(args) > 0 {
		switch args[0] {
		case "list", "add", "remove", "bundle":
			return runCertsTrustVerb(prog, args[0], args[1:], stdout, stderr, lookupEnv)
		}
	}
	_, _ = fmt.Fprintf(stderr, certsTrustUsage, prog)
	return exitUsage
}

func runCertsTrustVerb(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var (
		file, name, out string
		dryRun          bool
	)
	usage := fmt.Sprintf(certsTrustUsage, prog) + "\nFlags:\n" + map[string]string{
		"add":    "  --file string      PEM file with one CA certificate (required)\n  --name string      display name (default: the certificate name)\n  --dry-run          check the certificate without saving it\n",
		"bundle": "  --out string       write the bundle to this file instead of stdout\n",
	}[verb] + commonFlagsHelp
	c, code, ok := parseCLICall(prog, "certs trust "+verb, usage, args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		switch verb {
		case "add":
			fs.StringVar(&file, "file", "", "PEM file with one CA certificate")
			fs.StringVar(&name, "name", "", "display name")
			fs.BoolVar(&dryRun, "dry-run", false, "check the certificate without saving it")
		case "bundle":
			fs.StringVar(&out, "out", "", "write the bundle to this file")
		}
	})
	if !ok {
		return code
	}
	ctx := context.Background()
	switch verb {
	case "list":
		return certsTrustList(ctx, c)
	case "add":
		if file == "" {
			return c.invalid("--file is required")
		}
		pem, err := os.ReadFile(file) //nolint:gosec // the operator names the certificate file to upload
		if err != nil {
			return c.invalid("read %s: %v", file, err)
		}
		res, err := c.client.AddTLSTrust(ctx, apiclient.AddTLSTrustRequest{Name: name, PEM: string(pem), DryRun: dryRun})
		if err != nil {
			return c.fail(fmt.Errorf("add trusted CA: %w", err))
		}
		return c.render(res, func() {
			for _, w := range res.Warnings {
				_, _ = fmt.Fprintf(c.stdout, "warning: %s\n", w)
			}
			verbText := "trusted"
			if res.DryRun {
				verbText = "valid, not saved:"
			}
			_, _ = fmt.Fprintf(c.stdout, "%s %s\n  subject      %s\n  expires      %s\n  fingerprint  %s\n", verbText, res.Anchor.Name, res.Anchor.Subject, res.Anchor.NotAfter.Format(time.DateOnly), res.Anchor.Fingerprint)
			if !res.DryRun {
				_, _ = fmt.Fprintf(c.stdout, "  id           %s\n", res.Anchor.ID)
			}
		})
	case "remove":
		if c.fs.NArg() != 1 {
			return c.invalid("certs trust remove needs one <id>")
		}
		id := c.fs.Arg(0)
		if err := c.client.DeleteTLSTrust(ctx, id); err != nil {
			return c.fail(fmt.Errorf("remove trusted CA: %w", err))
		}
		return c.render(map[string]string{"removed": id}, func() {
			_, _ = fmt.Fprintf(c.stdout, "removed %s\n", id)
		})
	default:
		return certsTrustBundle(ctx, c, out)
	}
}

func certsTrustList(ctx context.Context, c cliCall) int {
	l, err := c.client.ListTLSTrust(ctx)
	if err != nil {
		return c.fail(fmt.Errorf("list trusted CAs: %w", err))
	}
	return c.render(l, func() {
		if len(l.Anchors) == 0 {
			_, _ = fmt.Fprintln(c.stdout, "no own root CA is trusted")
			return
		}
		for _, a := range l.Anchors {
			_, _ = fmt.Fprintf(c.stdout, "%s  %s  %s  expires %s  added by %s  %.16s\n", a.ID, a.Name, a.Subject, a.NotAfter.Format(time.DateOnly), a.CreatedBy, a.Fingerprint)
		}
	})
}

func certsTrustBundle(ctx context.Context, c cliCall, out string) int {
	data, err := c.client.TLSTrustBundle(ctx)
	if err != nil {
		return c.fail(fmt.Errorf("download CA bundle: %w", err))
	}
	if out == "" {
		_, _ = c.stdout.Write(data)
		return exitOK
	}
	if err := os.WriteFile(out, data, 0o644); err != nil { //nolint:gosec // CA certificates are public
		return c.invalid("write %s: %v", out, err)
	}
	return c.render(map[string]any{"written": out, "bytes": len(data)}, func() {
		_, _ = fmt.Fprintf(c.stdout, "wrote %d bytes to %s\n", len(data), out)
	})
}
