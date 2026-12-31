package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/tlsreport"
)

func domainsTLSReportUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s domains tls-report [flags]

Probes every domain your apps own and prints the accepted TLS versions, chain
length, days left and what to fix. The exit code is 1 when any domain fails.
%[2]s`, prog, commonFlagsHelp)
}

func runDomainsTLSReport(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseCLICall(prog, "domains tls-report", domainsTLSReportUsage(prog), args, stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	rep, err := c.client.DomainTLSReport(context.Background())
	if err != nil {
		return c.fail(fmt.Errorf("tls report: %w", err))
	}
	if code := c.render(rep, func() { printTLSReport(stdout, rep.Domains, rep.Skipped) }); code != exitOK {
		return code
	}
	for _, r := range rep.Domains {
		if r.Status == tlsreport.StatusFail {
			return exitCheckFailed
		}
	}
	return exitOK
}

func printTLSReport(out io.Writer, rows []tlsreport.Row, skipped int) {
	if len(rows) == 0 {
		_, _ = fmt.Fprintln(out, "no domains")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "DOMAIN\tSTATUS\tVERSIONS\tCHAIN\tDAYS LEFT")
	for _, r := range rows {
		days := "-"
		if r.DaysLeft != nil {
			days = strconv.Itoa(*r.DaysLeft)
		}
		versions := strings.ReplaceAll(strings.Join(r.Versions, ","), "TLS ", "")
		if versions == "" {
			versions = "-"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\n", r.Domain, r.Status, versions, len(r.Chain), days)
	}
	_ = tw.Flush()
	for _, r := range rows {
		for _, i := range r.Issues {
			_, _ = fmt.Fprintf(out, "%s: %s\n", r.Domain, i.Fix)
		}
	}
	if skipped > 0 {
		_, _ = fmt.Fprintf(out, "%d more domains were not checked\n", skipped)
	}
}
