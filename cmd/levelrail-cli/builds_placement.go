package main

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runBuildsPlacement implements "builds placement show|set".
func runBuildsPlacement(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 || (args[0] != "show" && args[0] != "set") {
		_, _ = fmt.Fprint(stderr, buildsUsage(prog))
		return exitUsage
	}
	var order, def, policy string
	var fs *flag.FlagSet
	define := func(f *flag.FlagSet) {
		fs = f
		if args[0] == "set" {
			f.StringVar(&order, "order", "", "node ids, first builds first, comma separated (control_plane is the control plane)")
			f.StringVar(&def, "default", "", "default build node id")
			f.StringVar(&policy, "control-plane", "", "last_resort, never or allow")
		}
	}
	c, code, ok := parseBuildsCall(prog, "builds placement "+args[0], args[1:], stderr, lookupEnv, define)
	if !ok {
		return code
	}
	cur, err := c.client.GetBuildPlacement(bg())
	if err != nil {
		return reportError(stdout, stderr, c.jsonO, fmt.Errorf("builds placement %s: %w", args[0], err))
	}
	if args[0] == "set" {
		req := apiclient.SetBuildPlacementRequest{Order: cur.Order, DefaultNode: cur.DefaultNode, ControlPlanePolicy: cur.ControlPlanePolicy}
		fs.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "order":
				req.Order = splitPlacementOrder(order)
			case "default":
				req.DefaultNode = def
			case "control-plane":
				req.ControlPlanePolicy = policy
			}
		})
		if cur, err = c.client.SetBuildPlacement(bg(), req); err != nil {
			return reportError(stdout, stderr, c.jsonO, fmt.Errorf("builds placement set: %w", err))
		}
	}
	return writeScheduledTaskResult(stdout, stderr, c.of, cur, func() { printBuildPlacement(stdout, cur) })
}

func splitPlacementOrder(v string) []string {
	out := []string{}
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func printBuildPlacement(stdout io.Writer, p apiclient.BuildPlacement) {
	dash := func(v string) string {
		if v == "" {
			return "-"
		}
		return v
	}
	_, _ = fmt.Fprintf(stdout, "Control plane builds: %s\nDefault build node: %s\n", p.ControlPlanePolicy, dash(p.DefaultNode))
	for _, n := range p.Nodes {
		pos := "-"
		if n.Listed {
			pos = fmt.Sprint(n.Position)
		}
		_, _ = fmt.Fprintf(stdout, "  %-3s %-24s %-14s %-9s %-14s %d/%d slots\n", pos, n.Name, n.Kind, n.Status, dash(n.Arch), n.SlotsUsed, n.SlotsTotal)
	}
}
