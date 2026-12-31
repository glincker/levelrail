package main

import (
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func hubUsage(prog string) string {
	return fmt.Sprintf("Usage:\n  %[1]s hub [--app A] [--status S] [--kind deploy|pipeline] [--limit N] [--json]\n  %[1]s hub queue [--app A] [--kind K] [--state running|waiting] [--blocker B] [--project ID] [--json]\n  %[1]s hub list [--json]\n  %[1]s hub get ID [--json]\n  %[1]s hub inventory [--hub ID] [--kind K] [--region R] [--q TEXT] [--unlinked] [--limit N] [--offset N] [--json]   what runs where across every connected hub\n  %[1]s hub cloudflare <subcommand>   same as %[1]s cloudflare ...\n  %[1]s hub hetzner <subcommand>   Hetzner Cloud inventory and server actions\n  %[1]s hub digitalocean <subcommand>   DigitalOcean inventory and droplet actions\n  %[1]s hub aws <subcommand>   AWS connection and read-only inventory\n", prog)
}

// runHub implements "hub": recent deploys and pipeline runs in one table, then the build nodes.
func runHub(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 && args[0] == "queue" {
		return runHubQueue(prog, args[1:], stdout, stderr, lookupEnv)
	}
	if len(args) > 0 && args[0] == "list" {
		return runHubList(prog, args[1:], stdout, stderr, lookupEnv)
	}
	if len(args) > 0 && args[0] == "inventory" {
		return runHubInventory(prog, args[1:], stdout, stderr, lookupEnv)
	}
	if len(args) > 0 && args[0] == "get" {
		return runHubGet(prog, args[1:], stdout, stderr, lookupEnv)
	}
	if len(args) > 0 {
		if run, ok := hubProviders[args[0]]; ok {
			// The extra word makes the shared usage text read "hub cloudflare ...".
			return run(prog+" hub", args[1:], stdout, stderr, lookupEnv)
		}
	}
	var app, status, kind string
	var limit int
	c, code, ok := parseBuildsCall(prog, "hub", args, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&app, "app", "", "only runs of this app")
		fs.StringVar(&status, "status", "", "only runs with this status")
		fs.StringVar(&kind, "kind", "", "only deploy or pipeline runs")
		fs.IntVar(&limit, "limit", 0, "most rows to return (default and ceiling come from the hub settings)")
	})
	if !ok {
		return code
	}
	h, err := c.client.GetHub(bg(), apiclient.HubQuery{App: app, Status: status, Kind: kind, Limit: limit})
	if err != nil {
		return reportError(stdout, stderr, c.jsonO, fmt.Errorf("hub: %w", err))
	}
	return writeResult(stdout, stderr, c.of, h, func() { printHub(stdout, h) })
}

func printHub(stdout io.Writer, h apiclient.Hub) {
	tw := tabwriter.NewWriter(termWriter(stdout), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "KIND\tAPP\tRUN\tSTATUS\tTIME\tCACHE\tNODE")
	for _, r := range h.Runs {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", r.Kind, r.App, hubRunLabel(r), r.Status,
			(time.Duration(r.DurationMS) * time.Millisecond).Round(time.Second), hubCache(r), hubNode(r))
	}
	_ = tw.Flush()
	if len(h.Nodes) > 0 {
		_, _ = fmt.Fprintln(stdout)
		nw := tabwriter.NewWriter(termWriter(stdout), 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(nw, "NODE\tSTATUS\tSLOTS\tWAITING\tPRESSURE\tDRIVERS")
		for _, n := range h.Nodes {
			name := n.Name
			if n.Picked {
				name += " *"
			}
			if n.Elastic {
				name += " (elastic)"
			}
			drivers := "-"
			if len(n.Drivers) > 0 {
				drivers = strings.Join(n.Drivers, ",")
			}
			_, _ = fmt.Fprintf(nw, "%s\t%s\t%d/%d\t%d\t%s\t%s\n", name, n.Status, n.SlotsUsed, n.SlotsTotal, n.Waiting, n.Pressure, drivers)
		}
		_ = nw.Flush()
	}
	if h.NextCursor != "" {
		_, _ = fmt.Fprintf(stdout, "\nmore rows exist, raise --limit\n")
	}
}

func hubRunLabel(r apiclient.HubRun) string {
	if r.Name != "" {
		return r.Name + " " + hubShortID(r.ID)
	}
	return hubShortID(r.ID)
}

func hubShortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// hubCache folds the stage cache states into hit/total stages that report one.
func hubCache(r apiclient.HubRun) string {
	hit, known := 0, 0
	for _, s := range r.Stages {
		switch s.Cache.State {
		case "hit":
			hit++
			known++
		case "partial", "miss":
			known++
		}
	}
	if known == 0 {
		return "-"
	}
	return fmt.Sprintf("%d/%d", hit, known)
}

func hubNode(r apiclient.HubRun) string {
	for _, s := range r.Stages {
		if s.Node != nil && s.Node.ID != "" {
			return s.Node.ID
		}
	}
	return "-"
}
