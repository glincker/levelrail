package main

import (
	"flag"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// defineFwFilter adds the flags that pick whose traffic a firewall view counts.
func defineFwFilter(fs *flag.FlagSet, f *apiclient.FirewallEdgeFilter) {
	// ref: 8880a342ea66
	fs.StringVar(&f.Scope, "scope", "", "limit to one host (default: every host)")
	fs.StringVar(&f.App, "app", "", "limit to one app, all its domains together")
	fs.StringVar(&f.Source, "source", "", "limit to apps, platform (Levelrail itself) or other (unknown hosts and direct IP)")
}

func runFwBreakdown(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var filter apiclient.FirewallEdgeFilter
	var rng string
	c, code, ok := parseFirewallCall(prog, args, stderr, lookupEnv, fwSpec{label: "firewall ingress breakdown",
		summary: "Shows requests per app and domain: blocked, bots, errors and cache hits. Levelrail's own traffic is listed apart from the apps.",
		define: func(fs *flag.FlagSet) {
			defineFwFilter(fs, &filter)
			fs.StringVar(&rng, "range", "1h", "time range: 1h, 6h or 24h")
		}})
	if !ok {
		return code
	}
	b, err := c.client.FirewallEdgeBreakdown(bg(), filter, rng)
	if err != nil {
		return c.fail(stdout, stderr, "firewall breakdown", err)
	}
	return c.emit(stdout, stderr, b, func() { printFwBreakdown(stdout, b) })
}

func printFwBreakdown(out io.Writer, b apiclient.FirewallEdgeBreakdown) {
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "SOURCE\tREQUESTS\tBLOCKED\tBOTS\tERRORS\tCACHED\tORIGIN\tCACHE HITS")
	line := func(name string, n apiclient.FirewallEdgeNumbers, cacheOn bool) {
		hits := "off"
		if cacheOn {
			hits = fmt.Sprintf("%.0f%%", n.CacheHitRate*100)
		}
		_, _ = fmt.Fprintf(tw, "%s\t%d\t%d\t%d\t%d\t%d\t%d\t%s\n", name, n.Requests, n.Blocked, n.Bots, n.Errors, n.Cached, n.Origin, hits)
	}
	group := func(name string, g *apiclient.FirewallEdgeGroup) {
		if g == nil {
			return
		}
		line(name, g.FirewallEdgeNumbers, g.CacheEnabled)
		for _, d := range g.Domains {
			line("  "+d.Domain, d.FirewallEdgeNumbers, d.CacheEnabled)
		}
	}
	for i := range b.Apps {
		group(b.Apps[i].App, &b.Apps[i])
	}
	group("(other domains)", b.OtherDomains)
	group("(hosts over the counter cap)", b.Overflow)
	group("(Levelrail itself)", b.Platform)
	group("(direct IP)", b.Direct)
	group("(unknown hosts)", b.Unknown)
	_ = tw.Flush()
	_, _ = fmt.Fprintf(out, "last %s, apps only: %d requests, %d blocked, %d bots\n", b.Range, b.Totals.Requests, b.Totals.Blocked, b.Totals.Bots)
	if !b.DashboardOnEdge && !b.Limited {
		_, _ = fmt.Fprintln(out, "no dashboard domain is routed here, so dashboard traffic is not counted")
	}
}
