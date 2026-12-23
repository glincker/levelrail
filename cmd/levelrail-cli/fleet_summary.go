package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runFleet implements "fleet summary".
func runFleet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: edc738d1294e
	usage := func() {
		_, _ = fmt.Fprint(stderr, nodesSimpleUsage(prog+" fleet", "summary", "Shows workloads, servers, health, open risks, monthly cost and recent changes.\nServers and cost need root access."))
	}
	if len(args) == 0 || args[0] != "summary" {
		usage()
		return exitUsage
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "fleet summary", "print the summary as JSON", stderr)
	fs.Usage = usage
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.GetFleetSummary(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("fleet summary: %w", err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() { printFleetSummary(stdout, res) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printFleetSummary(out io.Writer, s apiclient.FleetSummary) {
	w := s.Workloads
	_, _ = fmt.Fprintf(out, "Workloads: %d apps, %d databases (%d healthy, %d unhealthy, %d other)\n", w.Apps, w.Databases, w.Healthy, w.Unhealthy, w.Other)
	if s.ServersVisible {
		online := 0
		for _, sv := range s.Servers {
			if sv.Online {
				online++
			}
		}
		_, _ = fmt.Fprintf(out, "Servers: %d of %d online%s%s\n", online, len(s.Servers), fleetGroupText("clouds", s.Clouds), fleetGroupText("regions", s.Regions))
	}
	if c := s.MonthlyCost; c != nil {
		amount := "unknown"
		if c.Amount != nil {
			amount = fmt.Sprintf("%.2f %s", *c.Amount, c.Currency)
		}
		if c.UnpricedServers > 0 {
			amount += fmt.Sprintf(" (%d servers without a price)", c.UnpricedServers)
		}
		_, _ = fmt.Fprintf(out, "Monthly cost: %s\n", amount)
	}
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintf(tw, "Open risks: %d\n", len(s.Risks))
	for _, r := range s.Risks {
		_, _ = fmt.Fprintf(tw, "  %s\t%s\t%s\n", r.Kind, r.ResourceKind, r.Resource)
	}
	_, _ = fmt.Fprintf(tw, "Recent changes: %d\n", len(s.Changes))
	for _, c := range s.Changes {
		_, _ = fmt.Fprintf(tw, "  %s\t%s %s\t%s\t%s\n", c.At.Format("2006-01-02 15:04"), c.Kind, c.Status, c.ResourceKind, c.Resource)
	}
	_ = tw.Flush()
}

func fleetGroupText(label string, groups []apiclient.FleetGroup) string {
	if len(groups) == 0 {
		return ""
	}
	parts := make([]string, len(groups))
	for i, g := range groups {
		parts[i] = fmt.Sprintf("%s %d", g.Name, g.Servers)
	}
	return "; " + label + ": " + strings.Join(parts, ", ")
}
