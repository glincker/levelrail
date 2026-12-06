package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func supplyChainSearchUsage(prog string) string {
	// ref: b8a0d92ec2db
	return fmt.Sprintf(`Usage:
  %[1]s supply-chain search <package|advisory-id> [--version V] [--kind package|advisory] [--limit N]

Lists every running app you can read that ships a package (exact name, any case)
or has a finding for an advisory id such as CVE-2026-1234, with the installed
version and the fix version when a scan reported one. Apps that could not be
fully searched are listed with the reason.
%[2]s`, prog, commonFlagsHelp)
}

func runSupplyChainSearch(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var req apiclient.SupplyChainSearchRequest
	c, code, ok := parseCLICall(prog, "supply-chain search", supplyChainSearchUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&req.Version, "version", "", "only this installed version")
		fs.StringVar(&req.Kind, "kind", "", "package or advisory; detected from the term when empty")
		fs.IntVar(&req.Limit, "limit", 0, "fewer results than the server cap")
	})
	if !ok {
		return code
	}
	if len(c.fs.Args()) != 1 {
		return c.invalid("expected exactly one package name or advisory id")
	}
	if req.Limit < 0 {
		return c.invalid("--limit must be a positive number")
	}
	req.Query = c.fs.Arg(0)
	res, err := c.client.SearchSupplyChain(context.Background(), req)
	if err != nil {
		return c.fail(fmt.Errorf("supply-chain search for %q: %w", req.Query, err))
	}
	return c.render(res, func() { printSupplyChainSearch(stdout, res) })
}

func printSupplyChainSearch(out io.Writer, res apiclient.SupplyChainSearchResult) {
	if len(res.Matches) == 0 {
		_, _ = fmt.Fprintf(out, "no match for %s %s in the searched apps\n", asciiOnly(res.Kind), clip(res.Query, 80))
	} else {
		tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "APP\tPACKAGE\tINSTALLED\tFIXED IN\tADVISORIES")
		for _, m := range res.Matches {
			ids := make([]string, 0, len(m.Advisories))
			for _, a := range m.Advisories {
				ids = append(ids, a.ID)
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", asciiOnly(m.App), orDash(asciiOnly(m.Package)), orDash(asciiOnly(m.Version)),
				orDash(asciiOnly(strings.Join(m.FixedVersions, ", "))), orDash(clip(strings.Join(ids, ", "), 60)))
		}
		_ = tw.Flush()
	}
	if res.Truncated {
		_, _ = fmt.Fprintf(out, "results cut at %d; narrow the search with --version\n", res.Limit)
	}
	cov := res.Coverage
	_, _ = fmt.Fprintf(out, "fully searched %d of %d running apps\n", cov.SearchedApps, cov.RunningApps)
	for _, u := range cov.Unsearched {
		_, _ = fmt.Fprintf(out, "  %s: %s\n", asciiOnly(u.App), asciiOnly(u.Reason))
	}
	if rest := cov.UnsearchedTotal - len(cov.Unsearched); rest > 0 {
		_, _ = fmt.Fprintf(out, "  and %d more\n", rest)
	}
}
