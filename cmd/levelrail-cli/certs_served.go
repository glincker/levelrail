package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"text/tabwriter"
)

func runCertsServed(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 47c88f99bc26
	label := "certs served"
	usage := fmt.Sprintf("Usage:\n  %s %s [--run] [flags]\n\nWhat every routed host really serves, compared with the certificate it should serve. --run checks now (root ability, once a minute).\n\nFlags:\n  --run   run the check now\n%s", prog, label, commonFlagsHelp)
	var run bool
	c, code, ok := parseCLICall(prog, label, usage, args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&run, "run", false, "run the check now")
	})
	if !ok {
		return code
	}
	get := c.client.GetTLSServed
	if run {
		get = c.client.CheckTLSServed
	}
	res, err := get(context.Background())
	if err != nil {
		return c.fail(fmt.Errorf("served certificate check: %w", err))
	}
	return c.render(res, func() {
		if res.CheckedAt == nil {
			_, _ = fmt.Fprintf(stdout, "no check has run yet, run: %s certs served --run\n", prog)
			return
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "HOST\tEXPECTED\tSERVED\tSTATUS\tDETAIL")
		for _, h := range res.Hosts {
			expected := h.Expected
			if h.CertName != "" {
				expected += " " + h.CertName
			}
			served := "-"
			if h.Fingerprint != "" {
				served = fmt.Sprintf("%s %.12s until %s", h.Issuer, h.Fingerprint, h.NotAfter.Format("2006-01-02"))
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", h.Host, expected, served, h.Status, h.Detail)
		}
		_ = tw.Flush()
		_, _ = fmt.Fprintf(stdout, "checked %s", res.CheckedAt.Format("2006-01-02 15:04 MST"))
		if res.Skipped > 0 {
			_, _ = fmt.Fprintf(stdout, ", %d hosts over the limit were skipped", res.Skipped)
		}
		_, _ = fmt.Fprintln(stdout)
	})
}
