package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const egressProposalReady = "ready"

var egressProposalText = map[string]string{
	"query_log_off":         "the DNS query log is off (set dns.query_log_enabled to true)",
	"privacy_counters_only": "DNS log privacy is counters_only, so no names are kept",
	"persistence_off":       "names are not saved (set dns.query_log_retention_hours to 168 or more)",
	"unavailable":           "this control plane has no DNS query log",
	"retention_short":       "names are kept for less time than asked (raise dns.query_log_retention_hours)",
	"invalid_host":          "not a host name an allowlist accepts",
	"lookup_failed":         "the lookup did not succeed",
	"bare_ip":               "connections to a bare IP address",
	"ports":                 "which port is used (443 is a guess)",
	"outside_mesh_dns":      "lookups that bypass the mesh DNS",
	"other_servers":         "lookups on servers without the mesh DNS",
}

// printEgressProposal lists the hosts with the given port and says what was not seen.
func printEgressProposal(w io.Writer, p apiclient.EgressProposal, port int) {
	// ref: 45b5212fa57f
	switch p.State {
	case "off":
		_, _ = fmt.Fprintf(w, "not watching: %s\n", codeText(egressProposalText, p.OffReason))
		return
	case "no_data":
		_, _ = fmt.Fprintln(w, "watching, no lookup from this app has been saved yet")
	case "watching":
		when := drillUnknown
		if p.ReadyAt != nil {
			when = p.ReadyAt.Format(time.RFC3339)
		}
		_, _ = fmt.Fprintf(w, "watching: %d hours seen, ready at %s\n", p.CoveredHours, when)
	default:
		_, _ = fmt.Fprintf(w, "%s: %d hours seen\n", sanitizeServerText(p.State), p.CoveredHours)
	}
	for _, code := range p.Warnings {
		_, _ = fmt.Fprintf(w, "warning: %s\n", codeText(egressProposalText, code))
	}
	if len(p.Hosts) > 0 {
		tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "HOST\tPORT\tLOOKUPS\tALLOWED NOW")
		for _, h := range p.Hosts {
			allowed := "no"
			if h.AlreadyAllowed {
				allowed = "yes"
			}
			_, _ = fmt.Fprintf(tw, "%s\t%d\t%d\t%s\n", sanitizeServerText(h.Host), port, h.Count, allowed)
		}
		_ = tw.Flush()
	}
	for _, s := range p.Skipped {
		_, _ = fmt.Fprintf(w, "left out: %s: %s\n", sanitizeServerText(s.Name), codeText(egressProposalText, s.ReasonCode))
	}
	if p.Truncated > 0 {
		_, _ = fmt.Fprintf(w, "%d more hosts are over the allowlist limit and are not listed\n", p.Truncated)
	}
	_, _ = fmt.Fprintln(w, "This cannot see:")
	for _, code := range p.CannotSee {
		_, _ = fmt.Fprintf(w, "  %s\n", codeText(egressProposalText, code))
	}
}

// egressAdditions is the current allowlist plus every proposed host it does not cover; nothing is removed.
func egressAdditions(current []apiclient.AppEgressAllow, p apiclient.EgressProposal, port int) (merged []apiclient.AppEgressAllow, added int) {
	merged = append(merged, current...)
	for _, h := range p.Hosts {
		if h.AlreadyAllowed {
			continue
		}
		merged = append(merged, apiclient.AppEgressAllow{Host: h.Host, Port: port})
		added++
	}
	return merged, added
}

func runAppsEgressPropose(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var days, port int
	var save, yes, early bool
	return runAPICmd(prog, apiCmd{
		label: "apps egress propose", usage: appsEgressUsage, args: 1,
		setup: func(fs *flag.FlagSet) {
			fs.IntVar(&days, "days", 0, "days of lookups to use, 1 to 30 (default 7)")
			fs.IntVar(&port, "port", 443, "port to allow for the proposed hosts (DNS does not show ports)")
			fs.BoolVar(&save, "save", false, "add the proposed hosts to the allowlist, which starts enforcing it")
			fs.BoolVar(&early, "early", false, "with --save, save before the watch is complete")
			fs.BoolVar(&yes, "yes", false, "with --save, do not ask")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			app := pos[0]
			p, err := c.AppEgressProposal(ctx, app, days)
			if err != nil || !save {
				return p, func(w io.Writer) { printEgressProposal(w, p, port) }, err
			}
			if p.State != egressProposalReady && !early {
				return nil, nil, newValidationError("the watch is not complete (state %s), nothing was saved; --early saves anyway", sanitizeServerText(p.State))
			}
			current, err := c.GetAppEgressPolicy(ctx, app)
			if err != nil {
				return nil, nil, err
			}
			merged, added := egressAdditions(current.Allow, p, port)
			if added == 0 {
				return nil, nil, newValidationError("there is no host to add, nothing was changed")
			}
			if !yes {
				printEgressProposal(stderr, p, port)
				question := fmt.Sprintf("Allow these %d hosts and refuse every other connection of %s", added, sanitizeServerText(app))
				if err := confirmAction(os.Stdin, stderr, question, false, "--yes"); err != nil {
					return nil, nil, err
				}
			}
			saved, err := c.SetAppEgressPolicy(ctx, app, apiclient.SetAppEgressPolicyRequest{Mode: "allowlist", Allow: merged})
			return saved, func(w io.Writer) {
				_, _ = fmt.Fprintf(w, "added %d hosts, the allowlist now has %d entries\nundo: %s apps egress clear %s\n", added, len(saved.Allow), prog, shellWord(app))
			}, err
		},
	}, args, stdout, stderr, lookupEnv)
}
