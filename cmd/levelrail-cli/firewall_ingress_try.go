package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/edgefw"
)

func (c fwCall) loadRule(id string) (*apiclient.FirewallEdgeRule, error) {
	rules, err := c.client.ListFirewallEdgeRules(bg())
	if err != nil {
		return nil, fmt.Errorf("load firewall rules: %w", err)
	}
	for i := range rules {
		if rules[i].ID == id {
			return &rules[i], nil
		}
	}
	return nil, errors.New("no rule with id " + id)
}

func runFwRulePromote(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var force bool
	c, code, ok := parseFirewallCall(prog, args, stderr, lookupEnv, fwSpec{label: "firewall ingress rules promote", argsHelp: "<id>", nargs: 1,
		summary: "Starts enforcing a rule that was only being tried.",
		define: func(fs *flag.FlagSet) {
			fs.BoolVar(&force, "force", false, "confirm a rule that would block your own address")
		}})
	if !ok {
		return code
	}
	cur, err := c.loadRule(c.args[0])
	if err != nil {
		return c.fail(stdout, stderr, "promote firewall rule", err)
	}
	if !cur.DryRun {
		return c.fail(stdout, stderr, "promote firewall rule", errors.New("rule "+cur.ID+" is already enforced"))
	}
	r := cur.Rule
	r.DryRun = false
	updated, err := c.client.UpdateFirewallEdgeRule(bg(), cur.ID, r, force)
	if err != nil {
		return c.fail(stdout, stderr, "promote firewall rule", err)
	}
	return c.emit(stdout, stderr, updated, func() { _, _ = fmt.Fprintf(stdout, "rule %s now enforces %s\n", updated.ID, updated.Action) })
}

func runFwRulePreview(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var rf fwRuleFlags
	c, code, ok := parseFirewallCall(prog, args, stderr, lookupEnv, fwSpec{label: "firewall ingress rules preview", argsHelp: "[<id>]", define: rf.define,
		summary: "Shows how many recent requests a rule would have matched. Name a stored rule or pass the flags of add."})
	if !ok {
		return code
	}
	var rule edgefw.Rule
	var err error
	if len(c.args) > 0 {
		cur, lerr := c.loadRule(c.args[0])
		if lerr != nil {
			return c.fail(stdout, stderr, "preview firewall rule", lerr)
		}
		rule = cur.Rule
	} else {
		if rule, err = rf.apply(edgefw.Rule{Enabled: true}, func(string) bool { return true }); err != nil {
			return reportError(stdout, stderr, c.jsonOut, newValidationError("%s", err.Error()))
		}
		if rule.Name == "" {
			rule.Name = "preview"
		}
		if rule.Action == "" {
			rule.Action = edgefw.ActionDeny
		}
	}
	p, err := c.client.PreviewFirewallEdgeRule(bg(), rule)
	if err != nil {
		return c.fail(stdout, stderr, "preview firewall rule", err)
	}
	return c.emit(stdout, stderr, p, func() { printFwPreview(stdout, p) })
}

func printFwPreview(out io.Writer, p edgefw.Preview) {
	if len(p.Unsupported) > 0 {
		names := make([]string, len(p.Unsupported))
		for i, f := range p.Unsupported {
			names[i] = string(f)
		}
		_, _ = fmt.Fprintf(out, "no preview: %s is not kept for past requests. Add the rule with --try and watch its hits instead\n", strings.Join(names, ", "))
		return
	}
	_, _ = fmt.Fprintf(out, "matches %d of the last %d requests, from %d clients; %d of them were answered without an error\n", p.Matched, p.Scanned, p.Clients, p.MatchedOK)
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	for _, s := range p.Samples {
		_, _ = fmt.Fprintf(tw, "%d\t%s\t%s%s\n", s.Count, s.Method, s.Host, s.Path)
	}
	_ = tw.Flush()
}

func runFwVerified(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	verb := ""
	if len(args) > 0 {
		verb = args[0]
	}
	spec := fwSpec{label: "firewall ingress verified " + verb, summary: "Manages good bots and monitors that skip challenges, bans and the bad bot list once their address is proven."}
	var add edgefw.VerifiedClient
	var dns, ranges string
	switch verb {
	case "list", "on", "off":
	case "remove":
		spec.argsHelp, spec.nargs = "<name>", 1
	case "add":
		spec.define = func(fs *flag.FlagSet) {
			fs.StringVar(&add.Name, "name", "", "name of the bot or monitor (required)")
			fs.StringVar(&add.UserAgent, "user-agent", "", "text its user agent contains (required)")
			fs.StringVar(&dns, "dns", "", "comma separated domains its address resolves to and from")
			fs.StringVar(&ranges, "ranges", "", "comma separated addresses or CIDR ranges it uses")
		}
	default:
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %[1]s firewall ingress verified list|on|off\n  %[1]s firewall ingress verified add [flags]\n  %[1]s firewall ingress verified remove <name>\n", prog)
		return exitUsage
	}
	c, code, ok := parseFirewallCall(prog, args[1:], stderr, lookupEnv, spec)
	if !ok {
		return code
	}
	cur, err := c.client.FirewallEdgeSettings(bg())
	if err != nil {
		return c.fail(stdout, stderr, "load firewall settings", err)
	}
	s := cur.Settings
	switch verb {
	case "on", "off":
		s.VerifiedBots = verb == "on"
	case "add":
		add.DNSSuffixes, add.Ranges = splitCSV(dns), splitCSV(ranges)
		s.VerifiedClients = append(slices.Clone(s.VerifiedClients), add)
	case "remove":
		s.VerifiedClients = slices.DeleteFunc(slices.Clone(s.VerifiedClients), func(v edgefw.VerifiedClient) bool { return v.Name == c.args[0] })
		if len(s.VerifiedClients) == len(cur.VerifiedClients) {
			return c.fail(stdout, stderr, "remove verified client", errors.New("no entry named "+c.args[0]+" was added here"))
		}
	}
	if verb != "list" {
		if cur, err = c.client.SetFirewallEdgeSettings(bg(), s); err != nil {
			return c.fail(stdout, stderr, "set verified clients", err)
		}
	}
	return c.emit(stdout, stderr, cur, func() { printFwVerified(stdout, cur) })
}

func printFwVerified(out io.Writer, s apiclient.FirewallEdgeSettings) {
	state := "off"
	if s.VerifiedBots {
		state = "on"
	}
	_, _ = fmt.Fprintf(out, "verified bots: %s\n", state)
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "NAME\tUSER AGENT\tPROOF\tSOURCE")
	row := func(v edgefw.VerifiedClient, source string) {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", v.Name, v.UserAgent, strings.Join(append(slices.Clone(v.DNSSuffixes), v.Ranges...), ", "), source)
	}
	for _, v := range s.DefaultVerifiedClients {
		row(v, "shipped")
	}
	for _, v := range s.VerifiedClients {
		row(v, "added")
	}
	_ = tw.Flush()
}
