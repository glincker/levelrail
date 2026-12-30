package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strconv"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runHubInventory prints what runs where across every connected hub, read-only.
func runHubInventory(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 65805c2d9192
	var f apiclient.HubInventoryQuery
	cmd := apiCmd{label: "hub inventory", usage: hubUsage,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&f.Hub, "hub", "", "only this hub (cloudflare, hetzner, digitalocean, aws)")
			fs.StringVar(&f.Kind, "kind", "", "server, firewall, network, volume, dns_zone or load_balancer")
			fs.StringVar(&f.Region, "region", "", "only this region or location")
			fs.StringVar(&f.Q, "q", "", "match id, name, address or label")
			fs.BoolVar(&f.Unlinked, "unlinked", false, "only objects not tied to a Levelrail node or app")
			fs.IntVar(&f.Limit, "limit", 0, "rows per page (0 uses the server default)")
			fs.IntVar(&f.Offset, "offset", 0, "rows to skip")
		},
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			out, err := c.ListHubInventory(ctx, f)
			if out.Items == nil {
				out.Items = []apiclient.HubInventoryRow{}
			}
			return out, func(w io.Writer) { printHubInventory(w, out) }, err
		}}
	return runAPICmd(prog, cmd, args, stdout, stderr, lookupEnv)
}

func printHubInventory(w io.Writer, p apiclient.HubInventoryPage) {
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "HUB\tKIND\tNAME\tREGION\tSTATE\tADDRESS\tCOST\tLINKED")
	for _, r := range p.Items {
		addr := r.PublicIP
		if addr == "" {
			addr = r.PrivateIP
		}
		cost, linked := "-", "-"
		if r.MonthlyCost != nil {
			cost = strconv.FormatFloat(*r.MonthlyCost, 'f', 2, 64)
		}
		if r.LinkedNode != nil {
			linked = "node " + r.LinkedNode.Name
		} else if r.LinkedApp != "" {
			linked = "app " + r.LinkedApp
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", r.Hub, r.Kind, orDash(r.Name), orDash(r.Region), orDash(r.State), orDash(addr), cost, linked)
	}
	_ = tw.Flush()
	_, _ = fmt.Fprintf(w, "%d of %d objects\n", len(p.Items), p.Total)
	for _, e := range p.Errors {
		_, _ = fmt.Fprintf(w, "hub %s: %s\n", e.Hub, e.Error)
	}
}
