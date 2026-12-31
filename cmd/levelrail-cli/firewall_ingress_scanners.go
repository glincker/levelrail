package main

import (
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/edgefw"
)

func runFwScanners(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	verb := ""
	if len(args) > 0 {
		verb = args[0]
	}
	spec := fwSpec{label: "firewall ingress scanners " + verb, summary: "Clients that probe known bad paths or hit many missing pages. Nothing is blocked unless the mode is block."}
	var mode, paths string
	var fs *flag.FlagSet
	switch verb {
	case "list":
	case "dismiss":
		spec.argsHelp, spec.nargs = "<ip>", 1
	case "set":
		spec.define = func(f *flag.FlagSet) {
			fs = f
			f.StringVar(&mode, "mode", "", "off, suggest or block (block bans a flagged client for a while)")
			f.StringVar(&paths, "paths", "", "comma separated probe paths (empty = shipped list)")
		}
	default:
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %[1]s firewall ingress scanners list\n  %[1]s firewall ingress scanners dismiss <ip>\n  %[1]s firewall ingress scanners set [flags]\n", prog)
		return exitUsage
	}
	c, code, ok := parseFirewallCall(prog, args[1:], stderr, lookupEnv, spec)
	if !ok {
		return code
	}
	switch verb {
	case "dismiss":
		if err := c.client.DismissFirewallEdgeScanner(bg(), c.args[0]); err != nil {
			return c.fail(stdout, stderr, "dismiss scanner", err)
		}
		return c.emit(stdout, stderr, map[string]bool{"dismissed": true}, func() { _, _ = fmt.Fprintf(stdout, "%s dismissed for a day\n", c.args[0]) })
	case "set":
		return c.setScanners(stdout, stderr, visited(fs), mode, paths)
	}
	list, err := c.client.ListFirewallEdgeScanners(bg())
	if err != nil {
		return c.fail(stdout, stderr, "list scanners", err)
	}
	return c.emit(stdout, stderr, list, func() { printFwScanners(stdout, prog, list) })
}

func (c fwCall) setScanners(stdout, stderr io.Writer, seen func(string) bool, mode, paths string) int {
	cur, err := c.client.FirewallEdgeSettings(bg())
	if err != nil {
		return c.fail(stdout, stderr, "load firewall settings", err)
	}
	s := cur.Settings
	if seen("mode") {
		s.ScannerMode = edgefw.ScanMode(mode)
	}
	if seen("paths") {
		s.ScannerPaths = splitCSV(paths)
	}
	if cur, err = c.client.SetFirewallEdgeSettings(bg(), s); err != nil {
		return c.fail(stdout, stderr, "set scanner detection", err)
	}
	return c.emit(stdout, stderr, cur, func() {
		_, _ = fmt.Fprintf(stdout, "scanner detection: %s (%d custom paths, %d in the shipped list)\n", cur.ScannerMode, len(cur.ScannerPaths), len(cur.DefaultScannerPaths))
	})
}

func printFwScanners(out io.Writer, prog string, list []edgefw.Suspect) {
	if len(list) == 0 {
		_, _ = fmt.Fprintln(out, "no scanning clients seen")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "IP\tWHY\tPROBES\tMISSING\tPATHS")
	for _, s := range list {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\t%d\t%s\n", s.IP, s.Kind, s.Probes, s.NotFound, strings.Join(s.Paths, " "))
	}
	_ = tw.Flush()
	_, _ = fmt.Fprintf(out, "block one with: %s firewall ingress block <ip>\n", prog)
}
