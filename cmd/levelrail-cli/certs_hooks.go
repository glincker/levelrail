package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
)

func runCertsHooks(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 92c103f4567a
	if len(args) > 0 && args[0] == "test" {
		return runCertsHooksTest(prog, args[1:], stdout, stderr, lookupEnv)
	}
	label := "certs hooks"
	usage := fmt.Sprintf("Usage:\n  %s %s [flags]\n  %s %s test --host H [flags]\n\nWebhooks and pipelines that run when a certificate renews (root ability).\n\nFlags:\n%s", prog, label, prog, label, commonFlagsHelp)
	c, code, ok := parseCLICall(prog, label, usage, args, stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	res, err := c.client.GetTLSRenewHooks(context.Background())
	if err != nil {
		return c.fail(fmt.Errorf("certificate renewal hooks: %w", err))
	}
	return c.render(res, func() {
		if len(res.Webhooks) == 0 && len(res.Pipelines) == 0 {
			_, _ = fmt.Fprintln(stdout, "nothing runs on renewal: subscribe a webhook to cert.renewed or add on: cert_renewed to a pipeline")
			return
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "KIND\tNAME\tENABLED\tHOSTS\tID")
		for _, h := range res.Webhooks {
			_, _ = fmt.Fprintf(tw, "webhook\t%s\t%t\tall\t%s\n", h.Name, h.Enabled, h.ID)
		}
		for _, p := range res.Pipelines {
			hosts := "all"
			if len(p.Hosts) > 0 {
				hosts = strings.Join(p.Hosts, ",")
			}
			_, _ = fmt.Fprintf(tw, "pipeline\t%s\t%t\t%s\t%s\n", p.Name, p.Enabled, hosts, p.ID)
		}
		_ = tw.Flush()
	})
}

func runCertsHooksTest(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "certs hooks test"
	usage := fmt.Sprintf("Usage:\n  %s %s --host H [flags]\n\nSends a test cert.renewed event with the host's current certificate. Subscribed webhooks receive it and matching pipelines that set hosts run (root ability, audited, once a minute).\n\nFlags:\n  --host H   host to send the event for\n%s", prog, label, commonFlagsHelp)
	var host string
	c, code, ok := parseCLICall(prog, label, usage, args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&host, "host", "", "host to send the event for")
	})
	if !ok {
		return code
	}
	if host == "" {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	res, err := c.client.TestTLSRenewHook(context.Background(), host)
	if err != nil {
		return c.fail(fmt.Errorf("test certificate renewal hooks: %w", err))
	}
	return c.render(res, func() {
		_, _ = fmt.Fprintf(stdout, "test event sent for %s (%s certificate %.12s)\n", res.Host, res.Source, res.Fingerprint)
	})
}
